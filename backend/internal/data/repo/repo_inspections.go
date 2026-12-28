package repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspectionchecklist"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type IssueChecklistInput struct {
	IssueRequest
	ExpectedRevision int                      `json:"expectedRevision"`
	Name             string                   `json:"name"`
	Checks           []garage.InspectionCheck `json:"checks"`
}

type IssueInspectionInput struct {
	IssueRequest
	ChecklistID       uuid.UUID                 `json:"checklistId"`
	ChecklistRevision int                       `json:"checklistRevision"`
	VisitID           *uuid.UUID                `json:"visitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Date              string                    `json:"date"`
	PrivateNotes      string                    `json:"privateNotes"`
	Answers           []garage.InspectionAnswer `json:"answers"`
	Evidence          []EvidenceLink            `json:"evidence"`
}

const maxIssueEvidence = 25

func (in IssueChecklistInput) Normalized() IssueChecklistInput {
	in.Name = strings.TrimSpace(in.Name)
	in.Checks = slices.Clone(in.Checks)
	for i := range in.Checks {
		check := &in.Checks[i]
		check.Name = strings.TrimSpace(check.Name)
		check.Unit = strings.TrimSpace(check.Unit)
		check.Method = strings.TrimSpace(check.Method)
	}
	return in
}

func (r *GarageRepository) SaveIssueChecklist(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in IssueChecklistInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	in = in.Normalized()
	if err := errors.Join(garage.IssueText("checklist name", in.Name, 200, true), garage.ValidateInspectionChecks(in.Checks)); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		row, err := tx.GarageInspectionChecklist.Create().SetEntityID(itemID).SetName(in.Name).SetChecks(in.Checks).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	checklist, err := tx.GarageInspectionChecklist.Query().
		Where(garageinspectionchecklist.ID(id), garageinspectionchecklist.EntityID(itemID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(checklist.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	return id, tx.GarageInspectionChecklist.UpdateOne(checklist).SetName(in.Name).SetChecks(in.Checks).
		AddRevision(1).SetUpdatedAt(now).Exec(ctx)
}

func (r *GarageRepository) RecordIssueInspection(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in IssueInspectionInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	day, err := garageIssueDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := errors.Join(garage.IssueDate(in.Date, day), garage.IssueText("inspection notes", in.PrivateNotes, 4000, false)); err != nil {
		return uuid.Nil, err
	}
	checklist, err := tx.GarageInspectionChecklist.Query().
		Where(garageinspectionchecklist.ID(in.ChecklistID), garageinspectionchecklist.EntityID(itemID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(checklist.Revision, in.ChecklistRevision); err != nil {
		return uuid.Nil, err
	}
	results, err := garage.InspectionResults(checklist.Checks, in.Answers)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkIssueVisit(ctx, tx.Client(), gid, itemID, in.VisitID); err != nil {
		return uuid.Nil, err
	}
	row, err := tx.GarageInspection.Create().SetEntityID(itemID).SetChecklistID(checklist.ID).
		SetChecklistRevision(checklist.Revision).SetName(checklist.Name).SetDate(in.Date).
		SetPrivateNotes(in.PrivateNotes).SetResults(results).SetNillableVisitID(in.VisitID).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, writeIssueEvidence(ctx, tx, gid, issueEvidenceParent{inspection: &row.ID}, in.Evidence)
}

func checkIssueVisit(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, visitID *uuid.UUID) error {
	if visitID == nil {
		return nil
	}
	_, err := visitByID(db, gid, itemID, *visitID).OnlyID(ctx)
	return err
}

type issueEvidenceParent struct {
	observation *uuid.UUID
	inspection  *uuid.UUID
	task        *uuid.UUID
}

func writeIssueEvidence(ctx context.Context, tx *ent.Tx, gid uuid.UUID, owner issueEvidenceParent, links []EvidenceLink) error {
	if len(links) > maxIssueEvidence {
		return fmt.Errorf("%w: link at most 25 evidence files", garage.ErrIssueInput)
	}
	seen := make(map[struct {
		id   uuid.UUID
		kind string
	}]bool, len(links))
	for _, link := range links {
		key := struct {
			id   uuid.UUID
			kind string
		}{link.AttachmentID, link.Kind}
		validKind := link.Kind == "evidence" || (owner.task != nil && (link.Kind == "before" || link.Kind == "after"))
		if seen[key] || !validKind {
			return fmt.Errorf("%w: invalid or duplicate evidence", garage.ErrIssueInput)
		}
		seen[key] = true
		file, err := tx.Attachment.Query().Where(attachment.ID(link.AttachmentID),
			attachment.TypeNEQ(attachment.TypeThumbnail),
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
		if err != nil {
			return err
		}
		if _, err := LocalAttachmentPath(gid, file.Path, file.MimeType); err != nil {
			return fmt.Errorf("%w: choose a file stored in this collection", garage.ErrIssueInput)
		}
		if err := tx.GarageIssueEvidence.Create().SetNillableObservationID(owner.observation).
			SetNillableInspectionID(owner.inspection).SetNillableTaskID(owner.task).
			SetAttachmentID(link.AttachmentID).SetKind(link.Kind).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func issueEvidenceLink(row *ent.GarageIssueEvidence) EvidenceLink {
	link := EvidenceLink{AttachmentID: row.AttachmentID, Kind: row.Kind}
	if a := row.Edges.Attachment; a != nil && a.Edges.Entity != nil {
		link.ItemID = &a.Edges.Entity.ID
	}
	return link
}

func queryIssueEvidence(db *ent.Client) *ent.GarageIssueEvidenceQuery {
	return db.GarageIssueEvidence.Query().
		WithAttachment(func(q *ent.AttachmentQuery) { q.WithEntity() }).
		Order(ent.Asc(garageissueevidence.FieldKind, garageissueevidence.FieldID))
}
