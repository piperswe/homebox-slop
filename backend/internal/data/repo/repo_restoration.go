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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type RestorationProjectInput struct {
	IssueRequest
	ExpectedRevision int    `json:"expectedRevision"`
	Name             string `json:"name"`
	Status           string `json:"status"`
	PrivateNotes     string `json:"privateNotes"`
	BudgetMinor      *int64 `json:"budgetMinor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type RestorationTaskInput struct {
	IssueRequest
	ExpectedRevision int            `json:"expectedRevision"`
	Name             string         `json:"name"`
	Position         int            `json:"position"`
	Phase            string         `json:"phase"`
	Status           string         `json:"status"`
	Progress         int            `json:"progress"`
	IssueID          *uuid.UUID     `json:"issueId,omitempty"         extensions:"x-nullable,x-omitempty"`
	VisitID          *uuid.UUID     `json:"visitId,omitempty"         extensions:"x-nullable,x-omitempty"`
	PartID           *uuid.UUID     `json:"partId,omitempty"          extensions:"x-nullable,x-omitempty"`
	LocationID       *uuid.UUID     `json:"locationId,omitempty"      extensions:"x-nullable,x-omitempty"`
	StorageLabel     string         `json:"storageLabel"`
	PartWanted       string         `json:"partWanted"`
	Sourcing         string         `json:"sourcing"`
	Reversal         string         `json:"reversal"`
	PrivateNotes     string         `json:"privateNotes"`
	EstimateMinor    *int64         `json:"estimateMinor,omitempty"   extensions:"x-nullable,x-omitempty"`
	CommitmentMinor  *int64         `json:"commitmentMinor,omitempty" extensions:"x-nullable,x-omitempty"`
	Evidence         []EvidenceLink `json:"evidence"`
}

const maxRestorationTasks = 100

func restorationProject(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID) (*ent.GarageRestorationProject, error) {
	return db.GarageRestorationProject.Query().Where(garagerestorationproject.ID(id), garagerestorationproject.EntityID(itemID),
		garagerestorationproject.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
}

func validRestorationStatus(s string) bool {
	return slices.Contains([]string{"planned", "active", "blocked", "completed"}, s)
}

func planningMoney(value *int64) error {
	if value != nil && (*value < 0 || *value > 9007199254740991) {
		return fmt.Errorf("%w: planning amounts must be nonnegative exact minor units", garage.ErrIssueInput)
	}
	return nil
}

func planningCurrency(ctx context.Context, db *ent.Client, gid uuid.UUID, old string, hasAmount bool) (string, error) {
	if !hasAmount {
		return "", nil
	}
	if old != "" {
		return old, nil
	}
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return "", err
	}
	return g.Currency, nil
}

func (r *GarageRepository) SaveRestorationProject(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in RestorationProjectInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if err := errors.Join(garage.IssueText("project name", in.Name, 200, true),
		garage.IssueText("private project notes", in.PrivateNotes, 4000, false), planningMoney(in.BudgetMinor)); err != nil {
		return uuid.Nil, err
	}
	if !validRestorationStatus(in.Status) {
		return uuid.Nil, fmt.Errorf("%w: invalid restoration status", garage.ErrIssueInput)
	}
	name := strings.TrimSpace(in.Name)
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		currency, err := planningCurrency(ctx, tx.Client(), gid, "", in.BudgetMinor != nil)
		if err != nil {
			return uuid.Nil, err
		}
		row, err := tx.GarageRestorationProject.Create().SetEntityID(itemID).SetName(name).
			SetStatus(in.Status).SetPrivateNotes(in.PrivateNotes).SetNillableBudgetMinor(in.BudgetMinor).
			SetBudgetCurrency(currency).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	row, err := restorationProject(ctx, tx.Client(), gid, itemID, id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	currency, err := planningCurrency(ctx, tx.Client(), gid, row.BudgetCurrency, in.BudgetMinor != nil)
	if err != nil {
		return uuid.Nil, err
	}
	write := tx.GarageRestorationProject.UpdateOne(row).SetName(name).SetStatus(in.Status).
		SetPrivateNotes(in.PrivateNotes).SetBudgetCurrency(currency).AddRevision(1).SetUpdatedAt(now)
	if in.BudgetMinor == nil {
		write.ClearBudgetMinor()
	} else {
		write.SetBudgetMinor(*in.BudgetMinor)
	}
	return id, write.Exec(ctx)
}

func (r *GarageRepository) SaveRestorationTask(ctx context.Context, tx *ent.Tx, gid, itemID, projectID, id uuid.UUID, in RestorationTaskInput, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if _, err := restorationProject(ctx, tx.Client(), gid, itemID, projectID); err != nil {
		return uuid.Nil, err
	}
	if err := validateRestorationTask(ctx, tx.Client(), gid, itemID, in); err != nil {
		return uuid.Nil, err
	}
	row, err := saveRestorationTask(ctx, tx, gid, projectID, id, in, now)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.GarageIssueEvidence.Delete().Where(garageissueevidence.TaskID(row.ID)).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	return row.ID, writeIssueEvidence(ctx, tx, gid, issueEvidenceParent{task: &row.ID}, in.Evidence)
}

func validateRestorationTaskValues(in RestorationTaskInput) error {
	if err := errors.Join(
		garage.IssueText("task name", in.Name, 200, true),
		garage.IssueText("storage label", in.StorageLabel, 200, false),
		garage.IssueText("part wanted", in.PartWanted, 200, false),
		garage.IssueText("sourcing", in.Sourcing, 600, false),
		garage.IssueText("reversal instructions", in.Reversal, 4000, false),
		garage.IssueText("private task notes", in.PrivateNotes, 4000, false),
		planningMoney(in.EstimateMinor), planningMoney(in.CommitmentMinor),
	); err != nil {
		return err
	}
	if !validRestorationStatus(in.Status) || !slices.Contains([]string{"teardown", "storage", "sourcing", "work", "reassembly", "verification"}, in.Phase) ||
		in.Position < 0 || in.Position > 10000 || in.Progress < 0 || in.Progress > 100 || (in.Status == "completed") != (in.Progress == 100) {
		return fmt.Errorf("%w: invalid task phase, status, order, or progress", garage.ErrIssueInput)
	}
	return nil
}

func validateRestorationTask(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, in RestorationTaskInput) error {
	if err := validateRestorationTaskValues(in); err != nil {
		return err
	}
	if in.IssueID != nil {
		if _, err := checkedIssue(ctx, db, gid, itemID, *in.IssueID); err != nil {
			return err
		}
	}
	if err := checkIssueVisit(ctx, db, gid, itemID, in.VisitID); err != nil {
		return err
	}
	if in.PartID != nil {
		if _, err := db.Entity.Query().Where(entity.ID(*in.PartID), entity.IDNEQ(itemID), entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(false))).OnlyID(ctx); err != nil {
			return err
		}
	}
	if in.LocationID != nil {
		if _, err := db.Entity.Query().Where(entity.ID(*in.LocationID), entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true))).OnlyID(ctx); err != nil {
			return err
		}
	}
	return nil
}

func saveRestorationTask(ctx context.Context, tx *ent.Tx, gid, projectID, id uuid.UUID, in RestorationTaskInput, now time.Time) (*ent.GarageRestorationTask, error) {
	amounts := in.EstimateMinor != nil || in.CommitmentMinor != nil
	name := strings.TrimSpace(in.Name)
	query := tx.GarageRestorationTask.Query().Where(garagerestorationtask.ProjectID(projectID))
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return nil, err
		}
		count, err := query.Count(ctx)
		if err != nil {
			return nil, err
		}
		if count >= maxRestorationTasks {
			return nil, fmt.Errorf("%w: a project may contain up to %d tasks", garage.ErrIssueInput, maxRestorationTasks)
		}
		currency, err := planningCurrency(ctx, tx.Client(), gid, "", amounts)
		if err != nil {
			return nil, err
		}
		return tx.GarageRestorationTask.Create().SetProjectID(projectID).SetName(name).
			SetPosition(in.Position).SetPhase(in.Phase).SetStatus(in.Status).SetProgress(in.Progress).
			SetNillableIssueID(in.IssueID).SetNillableVisitID(in.VisitID).SetNillablePartID(in.PartID).SetNillableLocationID(in.LocationID).
			SetStorageLabel(in.StorageLabel).SetPartWanted(in.PartWanted).SetSourcing(in.Sourcing).SetReversal(in.Reversal).
			SetPrivateNotes(in.PrivateNotes).SetNillableEstimateMinor(in.EstimateMinor).SetNillableCommitmentMinor(in.CommitmentMinor).
			SetPlanningCurrency(currency).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	}
	row, err := query.Where(garagerestorationtask.ID(id)).Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return nil, err
	}
	currency, err := planningCurrency(ctx, tx.Client(), gid, row.PlanningCurrency, amounts)
	if err != nil {
		return nil, err
	}
	write := tx.GarageRestorationTask.UpdateOne(row).SetName(name).SetPosition(in.Position).SetPhase(in.Phase).
		SetStatus(in.Status).SetProgress(in.Progress).SetStorageLabel(in.StorageLabel).SetPartWanted(in.PartWanted).
		SetSourcing(in.Sourcing).SetReversal(in.Reversal).SetPrivateNotes(in.PrivateNotes).SetPlanningCurrency(currency).
		AddRevision(1).SetUpdatedAt(now)
	if in.IssueID == nil {
		write.ClearIssueID()
	} else {
		write.SetIssueID(*in.IssueID)
	}
	if in.VisitID == nil {
		write.ClearVisitID()
	} else {
		write.SetVisitID(*in.VisitID)
	}
	if in.PartID == nil {
		write.ClearPartID()
	} else {
		write.SetPartID(*in.PartID)
	}
	if in.LocationID == nil {
		write.ClearLocationID()
	} else {
		write.SetLocationID(*in.LocationID)
	}
	if in.EstimateMinor == nil {
		write.ClearEstimateMinor()
	} else {
		write.SetEstimateMinor(*in.EstimateMinor)
	}
	if in.CommitmentMinor == nil {
		write.ClearCommitmentMinor()
	} else {
		write.SetCommitmentMinor(*in.CommitmentMinor)
	}
	return write.Save(ctx)
}
