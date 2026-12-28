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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuefollowup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type IssueRequest struct {
	RequestKey string `json:"requestKey" validate:"required,max_bytes=255"`
}

type IssueEdit struct {
	IssueRequest
	ExpectedRevision int        `json:"expectedRevision"`
	Title            string     `json:"title"`
	Symptoms         string     `json:"symptoms"`
	Severity         string     `json:"severity"`
	FirstDate        string     `json:"firstDate"`
	InspectionID     *uuid.UUID `json:"inspectionId,omitempty"    extensions:"x-nullable,x-omitempty"`
	InspectionCheck  *int       `json:"inspectionCheck,omitempty" extensions:"x-nullable,x-omitempty"`
}

type IssueTransitionInput struct {
	IssueRequest
	ExpectedRevision int               `json:"expectedRevision"`
	State            garage.IssueState `json:"state"`
	Notes            string            `json:"notes"`
}

type IssueObservationInput struct {
	IssueRequest
	Date         string         `json:"date"`
	Source       string         `json:"source"`
	Symptoms     string         `json:"symptoms"`
	Finding      string         `json:"finding"`
	PrivateNotes string         `json:"privateNotes"`
	Codes        []string       `json:"codes"`
	ReadingID    *uuid.UUID     `json:"readingId,omitempty" extensions:"x-nullable,x-omitempty"`
	Evidence     []EvidenceLink `json:"evidence"`
}

type IssueVisitInput struct {
	IssueRequest
	VisitID uuid.UUID `json:"visitId"`
	Notes   string    `json:"notes"`
}

type IssueFollowupInput struct {
	IssueRequest
	ExpectedRevision int    `json:"expectedRevision"`
	Title            string `json:"title"`
	DueDate          string `json:"dueDate"`
	Closed           bool   `json:"closed"`
}

func issuesForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageIssueQuery {
	return db.GarageIssue.Query().Where(garageissue.EntityID(itemID),
		garageissue.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func checkedIssue(ctx context.Context, db *ent.Client, gid, itemID, issueID uuid.UUID) (*ent.GarageIssue, error) {
	return issuesForItem(db, gid, itemID).Where(garageissue.ID(issueID)).Only(ctx)
}

func checkIssueWritable(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) error {
	item, err := serviceItem(ctx, db, gid, itemID)
	if err != nil {
		return err
	}
	if itemLifecycle(item) != garage.Active {
		return fmt.Errorf("%w: resume tracking before changing issue or restoration history", ErrVehicleIneligible)
	}
	return nil
}

func garageIssueDay(ctx context.Context, db *ent.Client, gid uuid.UUID, now time.Time) (string, error) {
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return "", err
	}
	return serviceDay(g.GarageTimeZone, now)
}

func (r *GarageRepository) SaveIssue(ctx context.Context, tx *ent.Tx, gid, itemID, issueID uuid.UUID, in IssueEdit, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if err := errors.Join(
		garage.IssueText("issue title", in.Title, 200, true),
		garage.IssueText("symptoms", in.Symptoms, 4000, false),
	); err != nil {
		return uuid.Nil, err
	}
	if !slices.Contains([]string{"low", "moderate", "high", "critical"}, in.Severity) {
		return uuid.Nil, fmt.Errorf("%w: invalid issue severity", garage.ErrIssueInput)
	}
	day, err := garageIssueDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	if in.FirstDate != "" {
		if err := garage.IssueDate(in.FirstDate, day); err != nil {
			return uuid.Nil, err
		}
	}
	in.Title = strings.TrimSpace(in.Title)
	if issueID != uuid.Nil {
		if in.InspectionID != nil || in.InspectionCheck != nil {
			return uuid.Nil, fmt.Errorf("%w: an existing issue keeps its inspection source", garage.ErrIssueInput)
		}
		row, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID)
		if err != nil {
			return uuid.Nil, err
		}
		if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		return issueID, tx.GarageIssue.UpdateOne(row).SetTitle(in.Title).SetSymptoms(in.Symptoms).
			SetSeverity(in.Severity).SetFirstDate(in.FirstDate).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	}
	if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if err := checkInspectionProposal(ctx, tx.Client(), itemID, &in); err != nil {
		return uuid.Nil, err
	}
	if in.FirstDate != "" {
		if err := garage.IssueDate(in.FirstDate, day); err != nil {
			return uuid.Nil, err
		}
	}
	row, err := tx.GarageIssue.Create().SetEntityID(itemID).SetTitle(in.Title).SetSymptoms(in.Symptoms).
		SetSeverity(in.Severity).SetFirstDate(in.FirstDate).SetNillableInspectionID(in.InspectionID).
		SetNillableInspectionCheck(in.InspectionCheck).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, tx.GarageIssueTransition.Create().SetIssueID(row.ID).SetRevision(row.Revision).
		SetState(row.State).SetDate(day).SetTimelineSequence(row.TimelineSequence).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
}

func checkInspectionProposal(ctx context.Context, db *ent.Client, itemID uuid.UUID, in *IssueEdit) error {
	if in.InspectionID == nil && in.InspectionCheck == nil {
		return nil
	}
	if in.InspectionID == nil || in.InspectionCheck == nil {
		return fmt.Errorf("%w: select an inspection and failed check to confirm", garage.ErrIssueInput)
	}
	report, err := db.GarageInspection.Query().Where(garageinspection.ID(*in.InspectionID), garageinspection.EntityID(itemID)).Only(ctx)
	if err != nil {
		return err
	}
	i := *in.InspectionCheck
	if i < 0 || i >= len(report.Results) || report.Results[i].Outcome != "fail" {
		return fmt.Errorf("%w: only a failed check can propose a new issue", garage.ErrIssueInput)
	}
	exists, err := db.GarageIssue.Query().Where(garageissue.InspectionIDEQ(report.ID), garageissue.InspectionCheckEQ(i)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrIssueAlreadyConfirmed
	}
	if in.FirstDate == "" {
		in.FirstDate = report.Date
	}
	return nil
}

var ErrIssueAlreadyConfirmed = errors.New("this failed check already has a confirmed issue")

func (r *GarageRepository) TransitionIssue(ctx context.Context, tx *ent.Tx, gid, itemID, issueID uuid.UUID, in IssueTransitionInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	row, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if !garage.IssueState(row.State).CanTransition(in.State) {
		return uuid.Nil, fmt.Errorf("%w: cannot change issue from %s to %s", garage.ErrIssueInput, row.State, in.State)
	}
	if err := garage.IssueText("transition notes", in.Notes, 4000,
		in.State == garage.IssueResolved || in.State == garage.IssueReopened); err != nil {
		return uuid.Nil, err
	}
	day, err := garageIssueDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	updated, err := tx.GarageIssue.UpdateOne(row).SetState(string(in.State)).AddRevision(1).
		AddTimelineSequence(1).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := tx.GarageIssueTransition.Create().SetIssueID(row.ID).SetRevision(row.Revision + 1).
		SetState(string(in.State)).SetDate(day).SetTimelineSequence(updated.TimelineSequence).SetNotes(in.Notes).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	if in.State == garage.IssueResolved {
		if _, err := tx.GarageIssueFollowup.Update().Where(garageissuefollowup.IssueID(issueID), garageissuefollowup.ClosedDate("")).
			SetClosedDate(day).AddRevision(1).SetUpdatedAt(now).Save(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	return row.ID, nil
}

func (r *GarageRepository) RecordIssueObservation(ctx context.Context, tx *ent.Tx, gid, itemID, issueID uuid.UUID, in IssueObservationInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if _, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID); err != nil {
		return uuid.Nil, err
	}
	day, err := garageIssueDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := errors.Join(
		garage.IssueDate(in.Date, day),
		garage.IssueText("observation source", in.Source, 100, true),
		garage.IssueText("observed symptoms", in.Symptoms, 4000, false),
		garage.IssueText("technician finding", in.Finding, 4000, false),
		garage.IssueText("private observation notes", in.PrivateNotes, 4000, false),
	); err != nil {
		return uuid.Nil, err
	}
	if strings.TrimSpace(in.Symptoms+in.Finding+in.PrivateNotes) == "" && in.ReadingID == nil && len(in.Codes)+len(in.Evidence) == 0 {
		return uuid.Nil, fmt.Errorf("%w: add an observation, reading, code, or evidence", garage.ErrIssueInput)
	}
	codes, err := issueObservationCodes(in.Codes)
	if err != nil {
		return uuid.Nil, err
	}
	if in.ReadingID != nil {
		found, err := tx.UsageReading.Query().Where(usagereading.ID(*in.ReadingID),
			usagereading.HasMeterWith(usagemeter.EntityID(itemID))).Exist(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		if !found {
			return uuid.Nil, &ent.NotFoundError{}
		}
	}
	issue, err := tx.GarageIssue.UpdateOneID(issueID).AddTimelineSequence(1).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	row, err := tx.GarageObservation.Create().SetIssueID(issueID).SetDate(in.Date).SetTimelineSequence(issue.TimelineSequence).
		SetSource(strings.TrimSpace(in.Source)).SetSymptoms(in.Symptoms).SetFinding(in.Finding).
		SetPrivateNotes(in.PrivateNotes).SetCodes(codes).SetNillableReadingID(in.ReadingID).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, writeIssueEvidence(ctx, tx, gid, issueEvidenceParent{observation: &row.ID}, in.Evidence)
}

func issueObservationCodes(input []string) ([]string, error) {
	codes := make([]string, 0, min(len(input), 30))
	for _, code := range input {
		code = strings.TrimSpace(code)
		if err := garage.IssueText("diagnostic code", code, 50, true); err != nil {
			return nil, err
		}
		if !slices.Contains(codes, code) {
			if len(codes) == 30 {
				return nil, fmt.Errorf("%w: supply at most 30 diagnostic codes", garage.ErrIssueInput)
			}
			codes = append(codes, code)
		}
	}
	return codes, nil
}

func (r *GarageRepository) LinkIssueVisit(ctx context.Context, tx *ent.Tx, gid, itemID, issueID uuid.UUID, in IssueVisitInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if _, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID); err != nil {
		return uuid.Nil, err
	}
	if err := garage.IssueText("repair notes", in.Notes, 4000, false); err != nil {
		return uuid.Nil, err
	}
	visit, err := visitByID(tx.Client(), gid, itemID, in.VisitID).WithEntry().Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	link, err := tx.GarageIssueVisit.Query().Where(garageissuevisit.IssueID(issueID), garageissuevisit.VisitIDEQ(in.VisitID)).Only(ctx)
	if err == nil {
		if link.Notes != in.Notes {
			return uuid.Nil, fmt.Errorf("%w: this visit is already linked", garage.ErrIssueInput)
		}
		return link.ID, nil
	}
	if !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	issue, err := tx.GarageIssue.UpdateOneID(issueID).AddTimelineSequence(1).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	entry := visit.Edges.Entry
	row, err := tx.GarageIssueVisit.Create().SetIssueID(issueID).SetVisitID(visit.ID).SetTimelineSequence(issue.TimelineSequence).
		SetDate(types.DateFromDBTime(entry.Date).String()).SetTitle(entry.Name).SetNotes(in.Notes).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func (r *GarageRepository) SaveIssueFollowup(ctx context.Context, tx *ent.Tx, gid, itemID, issueID, id uuid.UUID, in IssueFollowupInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	issue, err := checkedIssue(ctx, tx.Client(), gid, itemID, issueID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := errors.Join(garage.IssueText("follow-up title", in.Title, 200, true), garage.IssueDate(in.DueDate, "")); err != nil {
		return uuid.Nil, err
	}
	title := strings.TrimSpace(in.Title)
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		if issue.State == string(garage.IssueResolved) || in.Closed {
			return uuid.Nil, fmt.Errorf("%w: add an open follow-up to an unresolved issue", garage.ErrIssueInput)
		}
		if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
			return uuid.Nil, err
		}
		row, err := tx.GarageIssueFollowup.Create().SetIssueID(issueID).SetTitle(title).SetDueDate(in.DueDate).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	row, err := tx.GarageIssueFollowup.Query().Where(garageissuefollowup.ID(id), garageissuefollowup.IssueID(issueID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if row.ClosedDate != "" {
		return uuid.Nil, fmt.Errorf("%w: a closed follow-up is retained in history", garage.ErrIssueInput)
	}
	update := tx.GarageIssueFollowup.UpdateOne(row).SetTitle(title).SetDueDate(in.DueDate).AddRevision(1).SetUpdatedAt(now)
	if in.Closed {
		day, err := garageIssueDay(ctx, tx.Client(), gid, now)
		if err != nil {
			return uuid.Nil, err
		}
		update.SetClosedDate(day)
	}
	return id, update.Exec(ctx)
}
