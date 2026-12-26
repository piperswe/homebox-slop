package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type GarageProvenanceFields struct {
	garage.HistoricalDate
	PartID      *uuid.UUID `json:"partId,omitempty" extensions:"x-nullable,x-omitempty"`
	Kind        string     `json:"kind"`
	Subject     string     `json:"subject"`
	Originality string     `json:"originality"`
	Confidence  string     `json:"confidence"`
	Source      string     `json:"source"`
	Description string     `json:"description"`
}

type GarageProvenanceUpdate struct {
	ServiceCommand
	GarageProvenanceFields
}

type GarageProvenanceView struct {
	GarageProvenanceFields
	ID       uuid.UUID `json:"id"`
	PartName string    `json:"partName"`
	Revision int       `json:"revision"`
}

var provenanceKinds = []string{"previous_owner", "matching_numbers", "originality", "configuration", garageOwnershipOther}
var originalityValues = []string{"original", "restored", "period_correct", "modified", "unknown"}
var provenanceConfidence = []string{"verified", "reported", "uncertain"}

func provenanceForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageProvenanceQuery {
	return db.GarageProvenance.Query().Where(garageprovenance.EntityID(itemID),
		garageprovenance.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func validateGarageProvenance(in GarageProvenanceFields, today string) error {
	if !slices.Contains(provenanceKinds, in.Kind) || !slices.Contains(originalityValues, in.Originality) ||
		!slices.Contains(provenanceConfidence, in.Confidence) || !garage.ValidateOwnershipLabel(in.Subject, 255, true) ||
		!garage.ValidateOwnershipLabel(in.Source, 500, true) || !garage.ValidateOwnershipLabel(in.Description, 2500, false) {
		return fmt.Errorf("%w: enter a provenance subject, source and confidence", garage.ErrOwnershipInput)
	}
	if err := in.Validate(today); err != nil {
		return fmt.Errorf("%w: %w", garage.ErrOwnershipInput, err)
	}
	return nil
}

func (r *GarageRepository) SaveGarageProvenance(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in GarageProvenanceUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	local, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return uuid.Nil, err
	}
	in.Subject, in.Source = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Source)
	if err := validateGarageProvenance(in.GarageProvenanceFields, now.In(local).Format(time.DateOnly)); err != nil {
		return uuid.Nil, err
	}
	var partName string
	if in.PartID != nil {
		if *in.PartID == itemID {
			return uuid.Nil, fmt.Errorf("%w: select a distinct related part", garage.ErrOwnershipInput)
		}
		part, err := checkedOwnershipItem(ctx, tx.Client(), gid, *in.PartID)
		if err != nil {
			return uuid.Nil, err
		}
		partName = part.Name
	}
	if id == uuid.Nil {
		if in.ExpectedRevision != 0 {
			return uuid.Nil, ErrOwnershipRevision
		}
		row, err := tx.GarageProvenance.Create().SetEntityID(itemID).SetNillablePartID(in.PartID).SetPartName(partName).
			SetSubject(in.Subject).SetKind(in.Kind).SetOriginality(in.Originality).SetConfidence(in.Confidence).SetSource(in.Source).
			SetDescription(in.Description).SetPrecision(in.Precision).SetDateFrom(in.DateFrom).SetDateTo(in.DateTo).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	row, err := provenanceForItem(tx.Client(), gid, itemID).Where(garageprovenance.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if row.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	update := tx.GarageProvenance.UpdateOne(row).SetSubject(in.Subject).SetKind(in.Kind).SetOriginality(in.Originality).
		SetConfidence(in.Confidence).SetSource(in.Source).SetDescription(in.Description).
		SetPrecision(in.Precision).SetDateFrom(in.DateFrom).SetDateTo(in.DateTo).AddRevision(1).SetUpdatedAt(now)
	if in.PartID != nil {
		update.SetPartID(*in.PartID).SetPartName(partName)
	} else if row.PartID != nil {
		update.ClearPartID().SetPartName("")
	}
	return row.ID, update.Exec(ctx)
}

func garageProvenanceViews(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) ([]GarageProvenanceView, error) {
	rows, err := provenanceForItem(db, gid, itemID).Order(ent.Desc(garageprovenance.FieldDateFrom),
		ent.Desc(garageprovenance.FieldCreatedAt), ent.Asc(garageprovenance.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]GarageProvenanceView, 0, len(rows))
	for _, row := range rows {
		views = append(views, GarageProvenanceView{GarageProvenanceFields: provenanceFields(row),
			ID: row.ID, Revision: row.Revision, PartName: row.PartName})
	}
	return views, nil
}

func provenanceFields(row *ent.GarageProvenance) GarageProvenanceFields {
	return GarageProvenanceFields{
		HistoricalDate: garage.HistoricalDate{Precision: row.Precision, DateFrom: row.DateFrom, DateTo: row.DateTo},
		Subject:        row.Subject, PartID: row.PartID, Kind: row.Kind, Originality: row.Originality,
		Confidence: row.Confidence, Source: row.Source, Description: row.Description,
	}
}
