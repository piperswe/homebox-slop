package enrich

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// UndoSkip identifies a field that is no longer owned by the run.
type UndoSkip struct {
	Field  string `json:"Field"`
	Reason string `json:"Reason"`
}

// UndoReport lists the effects of undoing one run.
type UndoReport struct {
	Restored []string   `json:"restored"`
	Removed  int        `json:"removedAttachments"`
	Skipped  []UndoSkip `json:"skipped"`
}

type undoKey struct {
	kind, field string
	ref         uuid.UUID
}
type undoGroup struct{ first, last repo.ItemChange }

func undoGroups(rows []repo.ItemChange) []undoGroup {
	var groups []undoGroup
	indices := map[undoKey]int{}
	for _, row := range rows {
		if row.Actor.Kind != repo.ActorEnrichment || row.Imported {
			continue
		}
		k := undoKey{kind: row.Kind, field: row.Field}
		if row.RefID != nil {
			k.ref = *row.RefID
		}
		if i, ok := indices[k]; ok {
			groups[i].last = row
			continue
		}
		indices[k] = len(groups)
		groups = append(groups, undoGroup{row, row})
	}
	return groups
}

// Undo restores each unchanged field to its earliest pre-run value. Member
// answers and later edits remain authoritative even after a round trip.
func (w *Writer) Undo(ctx context.Context, gid, uid, runID uuid.UUID) (UndoReport, error) {
	var report UndoReport
	err := w.store.ApplyUserFiles(memberContext(ctx, uid), gid, runID, func(tx *repo.EnrichWrite) error {
		item, err := tx.Item()
		if err != nil {
			return err
		}
		rows, err := tx.History()
		if err != nil {
			return err
		}
		files, err := tx.Attachments()
		if err != nil {
			return err
		}
		live := map[uuid.UUID]bool{}
		for _, a := range files {
			live[a.ID] = true
		}
		released, err := tx.ReleaseRunClaims()
		if err != nil {
			return err
		}
		if err := w.undoGarage(ctx, tx, rows, &report); err != nil {
			return err
		}
		if err := undoCable(tx, rows, &report); err != nil {
			return err
		}
		groups := undoGroups(rows)
		for i := len(groups) - 1; i >= 0; i-- {
			g := groups[i]
			h := g.last
			if isNativeHistory(h.Kind) {
				continue
			}
			c := Change{Field: repo.ChangeField(h.Kind, h.Field), Value: writerJSON(historyText(g.first, g.first.Old))}
			if h.RefID != nil {
				c.Ref = *h.RefID
			}
			if h.Basis == receiptBasis && released == 0 {
				report.Skipped = append(report.Skipped, UndoSkip{c.Field, "Kept: the match was approved or changed since"})
				continue
			}
			if h.Kind == repo.HistoryAttachmentAdded {
				if !live[c.Ref] {
					continue
				}
				tx.HistoryBasis("enrich_undo", h.Source)
				err := tx.RemoveAttachment(c.Ref)
				if errors.Is(err, repo.ErrAttachmentReferenced) {
					report.Skipped = append(report.Skipped, UndoSkip{c.Field, "Used elsewhere"})
					continue
				}
				if err != nil {
					return err
				}
				report.Removed++
				stage := attachmentStage(h)
				if err := tx.Forget(string(stage)); err != nil {
					return err
				}
				continue
			}
			latest, ok, err := tx.NewestChange(c.Field, c.Ref)
			if err != nil {
				return err
			}
			current := currentText(item, c)
			if !ok || latest.ID != h.ID || current != historyText(h, h.New) {
				report.Skipped = append(report.Skipped, UndoSkip{c.Field, "Edited since the run"})
				continue
			}
			if current == asText(c.Value) {
				continue
			}
			tx.HistoryBasis("enrich_undo", h.Source)
			if err := setValue(tx, item, c, true); err != nil {
				return err
			}
			report.Restored = append(report.Restored, c.Field)
			stage := StageRecord
			switch c.Field {
			case lifetimeWarranty, warrantyExpires, warrantyDetails:
				stage = StageWarranty
			case repo.HistoryFieldMarketValue:
				stage = StageValue
			case purchaseDate, purchaseFrom, repo.HistoryFieldPurchasePrice:
				stage = StagePurchase
			case brandField, modelField, serial, barcode:
				stage = StageIdentify
			}
			if err := tx.Forget(string(stage)); err != nil {
				return err
			}
		}
		return tx.ForgetRun()
	})
	if err != nil {
		return UndoReport{}, err
	}
	return report, nil
}

func attachmentStage(h repo.ItemChange) Stage {
	if h.Field == "maintenance_schedule" {
		return StageGarage
	}
	stage := StageDocuments
	if h.Field == warrantyKey {
		stage = StageWarranty
	}
	if h.Basis == receiptBasis {
		stage = StagePurchase
	}
	if h.Basis == manifestBasis || binaryCategory(h.Field) || h.Field == "release_notes" {
		stage = StageDrivers
	}
	return stage
}

func isNativeHistory(kind string) bool {
	return kind == repo.HistoryVehicleProfile || kind == repo.HistoryCableProfile
}
