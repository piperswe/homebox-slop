package repo

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// MaintenanceEntryRepository is a repository for maintenance entries that are
// associated with an item in the database. An entry represents a maintenance event
// that has been performed on an item.
type MaintenanceEntryRepository struct {
	db *ent.Client
}

type MaintenanceEntryCreate struct {
	CompletedDate types.Date `json:"completedDate"`
	ScheduledDate types.Date `json:"scheduledDate"`
	Name          string     `json:"name"          validate:"required,max_bytes=255"`
	Description   string     `json:"description"   validate:"max_bytes=2500"`
	Cost          float64    `json:"cost,string"`
}

func (mc MaintenanceEntryCreate) Validate() error {
	if mc.CompletedDate.Time().IsZero() && mc.ScheduledDate.Time().IsZero() {
		return validate.NewRequestError(errors.New("either completedDate or scheduledDate must be set"), http.StatusBadRequest)
	}
	return nil
}

type MaintenanceEntryUpdate struct {
	CompletedDate types.Date `json:"completedDate"`
	ScheduledDate types.Date `json:"scheduledDate"`
	Name          string     `json:"name"          validate:"required,max_bytes=255"`
	Description   string     `json:"description"   validate:"max_bytes=2500"`
	Cost          float64    `json:"cost,string"`
}

func (mu MaintenanceEntryUpdate) Validate() error {
	if mu.CompletedDate.Time().IsZero() && mu.ScheduledDate.Time().IsZero() {
		return validate.NewRequestError(errors.New("either completedDate or scheduledDate must be set"), http.StatusBadRequest)
	}
	return nil
}

type (
	MaintenanceEntry struct {
		ID            uuid.UUID  `json:"id"`
		CompletedDate types.Date `json:"completedDate"`
		ScheduledDate types.Date `json:"scheduledDate"`
		Name          string     `json:"name"`
		Description   string     `json:"description"`
		Cost          float64    `json:"cost,string"`
	}
)

var (
	mapMaintenanceEntryErr  = mapTErrFunc(mapMaintenanceEntry)
	mapEachMaintenanceEntry = mapTEachFunc(mapMaintenanceEntry)
)

func mapMaintenanceEntry(entry *ent.MaintenanceEntry) MaintenanceEntry {
	return MaintenanceEntry{
		ID:            entry.ID,
		CompletedDate: types.DateFromDBTime(entry.Date),
		ScheduledDate: types.DateFromDBTime(entry.ScheduledDate),
		Name:          entry.Name,
		Description:   entry.Description,
		Cost:          entry.Cost,
	}
}

func (r *MaintenanceEntryRepository) GetScheduled(ctx context.Context, gid uuid.UUID, dt types.Date) ([]MaintenanceEntry, error) {
	g, err := r.db.Group.Get(ctx, gid)
	if ent.IsNotFound(err) {
		return []MaintenanceEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	settings := GarageSettings{Enabled: g.GarageEnabled, TimeZone: g.GarageTimeZone}
	incomplete := maintenanceentry.Or(maintenanceentry.DateIsNil(), maintenanceentry.DateEQ(time.Time{}))
	if settings.UsesCollectionCalendar() {
		incomplete = scheduledMaintenance(dt.Time())
	}
	entries, err := r.db.MaintenanceEntry.Query().
		Where(
			maintenanceentry.HasEntityWith(
				entity.HasGroupWith(group.ID(gid)),
				entity.Or(entity.Not(entity.HasVehicleProfile()), vehicleActivePredicate()),
			),
			maintenanceentry.ScheduledDate(dt.Time()),
			incomplete,
			withoutAppointment(""),
		).
		All(ctx)

	if err != nil {
		return nil, err
	}

	return mapEachMaintenanceEntry(entries), nil
}

func (r *MaintenanceEntryRepository) Create(ctx context.Context, gid, itemID uuid.UUID, input MaintenanceEntryCreate) (MaintenanceEntry, error) {
	// Verify the target item belongs to the caller's group before creating an
	// entry against it. Without this check, a caller in group A could POST a
	// maintenance entry to any item UUID guessed in group B; the entry would
	// then surface in B's maintenance log with no audit trail.
	owned, err := r.db.Entity.Query().
		Where(entity.ID(itemID), entity.HasGroupWith(group.ID(gid))).
		Exist(ctx)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	if !owned {
		return MaintenanceEntry{}, &ent.NotFoundError{}
	}

	item, err := r.db.MaintenanceEntry.Create().
		SetEntityID(itemID).
		SetDate(input.CompletedDate.Time()).
		SetScheduledDate(input.ScheduledDate.Time()).
		SetName(input.Name).
		SetDescription(input.Description).
		SetCost(input.Cost).
		Save(ctx)

	return mapMaintenanceEntryErr(item, err)
}

func (r *MaintenanceEntryRepository) Update(ctx context.Context, gid uuid.UUID, id uuid.UUID, input MaintenanceEntryUpdate) (MaintenanceEntry, error) {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureEditableMaintenance(ctx, tx.Client(), gid, id); err != nil {
		return MaintenanceEntry{}, err
	}
	item, err := tx.MaintenanceEntry.UpdateOneID(id).
		SetDate(input.CompletedDate.Time()).SetScheduledDate(input.ScheduledDate.Time()).
		SetName(input.Name).SetDescription(input.Description).SetCost(input.Cost).Save(ctx)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	return mapMaintenanceEntryErr(item, tx.Commit())
}

// MaintenanceEntryPatch preserves omitted values. A non-nil zero date clears
// the corresponding date. At least one scheduled or completed date must remain.
type MaintenanceEntryPatch struct {
	Name          *string
	Description   *string
	Cost          *float64
	ScheduledDate *types.Date
	CompletedDate *types.Date
}

func (p MaintenanceEntryPatch) valid() bool {
	return (p.Name != nil || p.Description != nil || p.Cost != nil || p.ScheduledDate != nil || p.CompletedDate != nil) &&
		(p.Name == nil || strings.TrimSpace(*p.Name) != "" && len(*p.Name) <= 255 && !strings.ContainsRune(*p.Name, 0)) &&
		(p.Description == nil || len(*p.Description) <= 2500 && !strings.ContainsRune(*p.Description, 0)) &&
		(p.Cost == nil || !math.IsNaN(*p.Cost) && !math.IsInf(*p.Cost, 0))
}

// Patch applies an atomic partial update to an editable entry in the collection.
func (r *MaintenanceEntryRepository) Patch(ctx context.Context, gid, id uuid.UUID, input MaintenanceEntryPatch) (MaintenanceEntry, error) {
	if !input.valid() {
		return MaintenanceEntry{}, validate.NewRequestError(errors.New("supply valid maintenance fields to update"), http.StatusBadRequest)
	}
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := tx.MaintenanceEntry.Query().Where(maintenanceentry.ID(id),
		maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	if err := requireLegacyMaintenance(ctx, tx.Client(), id); err != nil {
		return MaintenanceEntry{}, err
	}
	dates := MaintenanceEntryUpdate{
		CompletedDate: types.DateFromDBTime(current.Date),
		ScheduledDate: types.DateFromDBTime(current.ScheduledDate),
	}
	update := tx.MaintenanceEntry.UpdateOneID(id).SetNillableName(input.Name).
		SetNillableDescription(input.Description).SetNillableCost(input.Cost)
	if input.CompletedDate != nil {
		dates.CompletedDate = *input.CompletedDate
		update.SetDate(input.CompletedDate.Time())
	}
	if input.ScheduledDate != nil {
		dates.ScheduledDate = *input.ScheduledDate
		update.SetScheduledDate(input.ScheduledDate.Time())
	}
	if err := dates.Validate(); err != nil {
		return MaintenanceEntry{}, err
	}
	item, err := update.Save(ctx)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	return mapMaintenanceEntryErr(item, tx.Commit())
}

func (r *MaintenanceEntryRepository) GetMaintenanceByItemID(ctx context.Context, groupID, itemID uuid.UUID, filters MaintenanceFilters) ([]MaintenanceEntryWithDetails, error) {
	return r.listMaintenance(ctx, groupID, &itemID, filters, time.Now())
}

func ensureEditableMaintenance(ctx context.Context, db *ent.Client, gid, id uuid.UUID) error {
	found, err := db.MaintenanceEntry.Query().Where(maintenanceentry.ID(id),
		maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Exist(ctx)
	if err != nil {
		return err
	}
	if !found {
		return &ent.NotFoundError{}
	}
	return requireLegacyMaintenance(ctx, db, id)
}

func (r *MaintenanceEntryRepository) Delete(ctx context.Context, gid uuid.UUID, id uuid.UUID) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureEditableMaintenance(ctx, tx.Client(), gid, id); err != nil {
		return err
	}
	if err := tx.MaintenanceEntry.DeleteOneID(id).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

// Complete sets only the completion date, conditional on ownership and an empty
// date. A false result returns the date already recorded by another writer.
func (r *MaintenanceEntryRepository) Complete(ctx context.Context, gid, id uuid.UUID, date types.Date) (types.Date, bool, error) {
	if date.Time().IsZero() {
		return types.Date{}, false, validate.NewRequestError(errors.New("completion date is required"), http.StatusBadRequest)
	}
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return types.Date{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureEditableMaintenance(ctx, tx.Client(), gid, id); err != nil {
		return types.Date{}, false, err
	}
	owned := maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))
	n, err := tx.MaintenanceEntry.Update().Where(
		maintenanceentry.ID(id), owned,
		maintenanceentry.Or(maintenanceentry.DateIsNil(), maintenanceentry.DateEQ(time.Time{})),
	).SetDate(date.Time()).Save(ctx)
	if err != nil {
		return types.Date{}, false, err
	}
	if n == 1 {
		return date, true, tx.Commit()
	}
	current, err := tx.MaintenanceEntry.Query().Where(maintenanceentry.ID(id), owned).Only(ctx)
	if err != nil {
		return types.Date{}, false, err
	}
	return types.DateFromDBTime(current.Date), false, nil
}
