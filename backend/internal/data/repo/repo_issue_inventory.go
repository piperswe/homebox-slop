package repo

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspectionchecklist"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

var ErrRestorationReferenceType = errors.New("unlink the affected inventory from its restoration tasks before changing between items and locations")

type issueInventoryCount struct {
	Issues               int `json:"issues"`
	InspectionChecklists int `json:"inspectionChecklists"`
	Inspections          int `json:"inspections"`
	RestorationProjects  int `json:"restorationProjects"`
}

func (c issueInventoryCount) total() int {
	return c.Issues + c.InspectionChecklists + c.Inspections + c.RestorationProjects
}

func countIssueInventory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (issueInventoryCount, error) {
	scope := []predicate.Entity{entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid))}
	var out issueInventoryCount
	var err error
	out.Issues, err = db.GarageIssue.Query().Where(garageissue.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.InspectionChecklists, err = db.GarageInspectionChecklist.Query().Where(garageinspectionchecklist.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.Inspections, err = db.GarageInspection.Query().Where(garageinspection.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.RestorationProjects, err = db.GarageRestorationProject.Query().Where(garagerestorationproject.HasEntityWith(scope...)).Count(ctx)
	return out, err
}

// The caller holds the same storage mutation lock as restoration task writes.
func validateRestorationReferenceType(ctx context.Context, db *ent.Client, gid uuid.UUID, isLocation bool, item predicate.Entity) error {
	scope := entity.HasGroupWith(group.ID(gid))
	conflict := garagerestorationtask.HasLocationWith(item, scope)
	if isLocation {
		conflict = garagerestorationtask.HasPartWith(item, scope)
	}
	exists, err := db.GarageRestorationTask.Query().Where(conflict).Exist(ctx)
	if exists {
		return ErrRestorationReferenceType
	}
	return err
}

func hasRestorationTaskReference(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (bool, error) {
	scope := entity.HasGroupWith(group.ID(gid))
	return db.GarageRestorationTask.Query().Where(garagerestorationtask.Or(
		garagerestorationtask.HasPartWith(entity.ID(id), scope),
		garagerestorationtask.HasLocationWith(entity.ID(id), scope),
	)).Exist(ctx)
}

func removeItemIssues(ctx context.Context, tx *ent.Tx, filters []predicate.Entity) error {
	if _, err := tx.GarageRestorationProject.Delete().Where(garagerestorationproject.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageIssue.Delete().Where(garageissue.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageInspection.Delete().Where(garageinspection.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	_, err := tx.GarageInspectionChecklist.Delete().Where(garageinspectionchecklist.HasEntityWith(filters...)).Exec(ctx)
	return err
}
