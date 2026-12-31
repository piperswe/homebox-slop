package repo

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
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

const (
	maintenanceCostHistorical   = "historical"
	maintenanceCostUnclassified = "unclassified"
	maintenanceCostSuperseded   = "superseded"
)

// OptionalMaintenanceCost distinguishes an omitted cost, an explicit clear and a known amount.
type OptionalMaintenanceCost struct {
	Present bool
	Value   *float64
}

// UnmarshalJSON records the presence of the field even for a null value.
func (c *OptionalMaintenanceCost) UnmarshalJSON(data []byte) error {
	c.Present = true
	return json.Unmarshal(data, &c.Value)
}

// MarshalJSON writes the numeric value or an explicit clear.
func (c OptionalMaintenanceCost) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.Value)
}

// IsZero reports whether the field was omitted.
func (c OptionalMaintenanceCost) IsZero() bool {
	return !c.Present
}

// MaintenanceCostUpdate carries independently optional estimate and actual costs.
type MaintenanceCostUpdate struct {
	EstimatedCost OptionalMaintenanceCost `json:"estimatedCost,omitempty,omitzero" extensions:"x-nullable,x-omitempty" swaggertype:"number"`
	ActualCost    OptionalMaintenanceCost `json:"actualCost,omitempty,omitzero"    extensions:"x-nullable,x-omitempty" swaggertype:"number"`
}

func (c MaintenanceCostUpdate) supplied() bool {
	return c.EstimatedCost.Present || c.ActualCost.Present
}

func (c MaintenanceCostUpdate) validCosts() bool {
	for _, value := range []*float64{c.EstimatedCost.Value, c.ActualCost.Value} {
		if value != nil && (*value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0)) {
			return false
		}
	}
	return true
}

func maintenanceLegacyStatus(ctx context.Context, db *ent.Client, gid uuid.UUID, cost float64, date types.Date, now time.Time) (string, error) {
	day := date.String()
	if cost == 0 || !garage.ValidServiceDay(day) {
		return maintenanceCostUnclassified, nil
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return "", err
	}
	today, _, err := maintenanceCalendar(collection, now)
	if err != nil {
		return "", err
	}
	if day <= today {
		return maintenanceCostHistorical, nil
	}
	return maintenanceCostUnclassified, nil
}

type MaintenanceEntryCreate struct {
	MaintenanceCostUpdate
	CompletedDate types.Date `json:"completedDate"`
	ScheduledDate types.Date `json:"scheduledDate"`
	Name          string     `json:"name"          validate:"required,max_bytes=255"`
	Description   string     `json:"description"   validate:"max_bytes=2500"`
	Cost          float64    `json:"cost,string"`
}

func (mc MaintenanceEntryCreate) Validate() error {
	if !mc.validCosts() || math.IsNaN(mc.Cost) || math.IsInf(mc.Cost, 0) {
		return validate.NewRequestError(errors.New("supply valid maintenance cost amounts"), http.StatusBadRequest)
	}
	if mc.CompletedDate.Time().IsZero() && mc.ScheduledDate.Time().IsZero() {
		return validate.NewRequestError(errors.New("either completedDate or scheduledDate must be set"), http.StatusBadRequest)
	}
	return nil
}

type MaintenanceEntryUpdate struct {
	MaintenanceCostUpdate
	CompletedDate types.Date `json:"completedDate"`
	ScheduledDate types.Date `json:"scheduledDate"`
	Name          string     `json:"name"                  validate:"required,max_bytes=255"`
	Description   string     `json:"description"           validate:"max_bytes=2500"`
	Cost          *float64   `json:"cost,string,omitempty"`
}

func (mu MaintenanceEntryUpdate) Validate() error {
	if mu.CompletedDate.Time().IsZero() && mu.ScheduledDate.Time().IsZero() {
		return validate.NewRequestError(errors.New("either completedDate or scheduledDate must be set"), http.StatusBadRequest)
	}
	return nil
}

// MaintenanceEntry contains an item's maintenance dates and recorded costs.
type MaintenanceEntry struct {
	ID                 uuid.UUID  `json:"id"`
	CompletedDate      types.Date `json:"completedDate"`
	ScheduledDate      types.Date `json:"scheduledDate"`
	Name               string     `json:"name"`
	Description        string     `json:"description"`
	Cost               float64    `json:"cost,string"`
	EstimatedCost      *float64   `json:"estimatedCost,omitempty" extensions:"x-nullable,x-omitempty"`
	ActualCost         *float64   `json:"actualCost,omitempty"    extensions:"x-nullable,x-omitempty"`
	LegacyCostEligible bool       `json:"legacyCostEligible"`
}

// MaintenanceCompletion records the date of an atomic completion.
type MaintenanceCompletion struct {
	CompletedDate types.Date `json:"completedDate"`
}

var (
	mapMaintenanceEntryErr  = mapTErrFunc(mapMaintenanceEntry)
	mapEachMaintenanceEntry = mapTEachFunc(mapMaintenanceEntry)
)

func mapMaintenanceEntry(entry *ent.MaintenanceEntry) MaintenanceEntry {
	return MaintenanceEntry{
		ID:                 entry.ID,
		CompletedDate:      types.DateFromDBTime(entry.Date),
		ScheduledDate:      types.DateFromDBTime(entry.ScheduledDate),
		Name:               entry.Name,
		Description:        entry.Description,
		Cost:               entry.Cost,
		EstimatedCost:      entry.EstimatedCost,
		ActualCost:         entry.ActualCost,
		LegacyCostEligible: maintenanceLegacyCostEligible(entry),
	}
}

func maintenanceLegacyCostEligible(entry *ent.MaintenanceEntry) bool {
	return entry.LegacyCostStatus == maintenanceCostHistorical && entry.Cost != 0
}

func maintenanceInventorySpend(entry *ent.MaintenanceEntry, completed bool) *float64 {
	if entry.ActualCost != nil {
		return entry.ActualCost
	}
	if completed && maintenanceLegacyCostEligible(entry) {
		return &entry.Cost
	}
	return nil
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
	return r.create(ctx, gid, itemID, input, time.Now())
}

func (r *MaintenanceEntryRepository) create(ctx context.Context, gid, itemID uuid.UUID, input MaintenanceEntryCreate, now time.Time) (MaintenanceEntry, error) {
	// Verify the target item belongs to the caller's group before creating an
	// entry against it. Without this check, a caller in group A could POST a
	// maintenance entry to any item UUID guessed in group B; the entry would
	// then surface in B's maintenance log with no audit trail.
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	defer func() { _ = tx.Rollback() }()
	owned, err := tx.Entity.Query().
		Where(entity.ID(itemID), entity.HasGroupWith(group.ID(gid))).
		Exist(ctx)
	if err != nil {
		return MaintenanceEntry{}, err
	}
	if !owned {
		return MaintenanceEntry{}, &ent.NotFoundError{}
	}

	legacyStatus := maintenanceCostSuperseded
	if !input.supplied() {
		legacyStatus, err = maintenanceLegacyStatus(ctx, tx.Client(), gid, input.Cost, input.CompletedDate, now)
		if err != nil {
			return MaintenanceEntry{}, err
		}
	}
	item, err := tx.MaintenanceEntry.Create().
		SetEntityID(itemID).
		SetDate(input.CompletedDate.Time()).
		SetScheduledDate(input.ScheduledDate.Time()).
		SetName(input.Name).
		SetDescription(input.Description).
		SetCost(input.Cost).
		SetNillableEstimatedCost(input.EstimatedCost.Value).
		SetNillableActualCost(input.ActualCost.Value).
		SetLegacyCostStatus(legacyStatus).
		Save(ctx)

	if err != nil {
		return MaintenanceEntry{}, err
	}
	return mapMaintenanceEntryErr(item, tx.Commit())
}

func (r *MaintenanceEntryRepository) Update(ctx context.Context, gid uuid.UUID, id uuid.UUID, input MaintenanceEntryUpdate) (MaintenanceEntry, error) {
	return r.Patch(ctx, gid, id, MaintenanceEntryPatch{
		MaintenanceCostUpdate: input.MaintenanceCostUpdate,
		Name:                  &input.Name, Description: &input.Description, Cost: input.Cost,
		CompletedDate: &input.CompletedDate, ScheduledDate: &input.ScheduledDate,
	})
}

// MaintenanceEntryPatch preserves omitted values. A non-nil zero date clears
// the corresponding date. At least one scheduled or completed date must remain.
type MaintenanceEntryPatch struct {
	MaintenanceCostUpdate
	Name          *string
	Description   *string
	Cost          *float64
	ScheduledDate *types.Date
	CompletedDate *types.Date
}

func (p MaintenanceEntryPatch) valid() bool {
	return (p.Name != nil || p.Description != nil || p.Cost != nil || p.ScheduledDate != nil || p.CompletedDate != nil ||
		p.supplied()) && p.validCosts() &&
		(p.Name == nil || strings.TrimSpace(*p.Name) != "" && len(*p.Name) <= 255 && !strings.ContainsRune(*p.Name, 0)) &&
		(p.Description == nil || len(*p.Description) <= 2500 && !strings.ContainsRune(*p.Description, 0)) &&
		(p.Cost == nil || !math.IsNaN(*p.Cost) && !math.IsInf(*p.Cost, 0))
}

// Patch applies an atomic partial update to an editable entry in the collection.
func (r *MaintenanceEntryRepository) Patch(ctx context.Context, gid, id uuid.UUID, input MaintenanceEntryPatch) (MaintenanceEntry, error) {
	return r.patch(ctx, gid, id, input, time.Now())
}

func (r *MaintenanceEntryRepository) patch(ctx context.Context, gid, id uuid.UUID, input MaintenanceEntryPatch, now time.Time) (MaintenanceEntry, error) {
	if !input.valid() {
		return MaintenanceEntry{}, validate.NewRequestError(errors.New("supply valid maintenance fields to update"), http.StatusBadRequest)
	}
	ctx = withChangeSet(ctx)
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
	if input.EstimatedCost.Present {
		if input.EstimatedCost.Value == nil {
			update.ClearEstimatedCost()
		} else {
			update.SetEstimatedCost(*input.EstimatedCost.Value)
		}
	}
	if input.ActualCost.Present {
		update.SetLegacyCostStatus(maintenanceCostSuperseded)
		if input.ActualCost.Value == nil {
			update.ClearActualCost()
		} else {
			update.SetActualCost(*input.ActualCost.Value)
		}
	} else if input.Cost != nil && *input.Cost != current.Cost && current.LegacyCostStatus != maintenanceCostSuperseded {
		status, err := maintenanceLegacyStatus(ctx, tx.Client(), gid, *input.Cost, dates.CompletedDate, now)
		if err != nil {
			return MaintenanceEntry{}, err
		}
		update.SetLegacyCostStatus(status)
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
	ctx = withChangeSet(ctx)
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

// CompleteLocal validates the day using the collection calendar or the caller's local calendar.
func (r *MaintenanceEntryRepository) CompleteLocal(ctx context.Context, gid, id uuid.UUID, date types.Date, localZone string) (types.Date, bool, error) {
	g, err := r.db.Group.Get(ctx, gid)
	if err != nil {
		return types.Date{}, false, err
	}
	settings := GarageSettings{Enabled: g.GarageEnabled, TimeZone: g.GarageTimeZone}
	zone := localZone
	if settings.UsesCollectionCalendar() {
		zone = settings.TimeZone
	}
	if zone == "" {
		zone = time.UTC.String()
	}
	today, err := serviceDay(zone, time.Now())
	day := date.String()
	if err != nil || !garage.ValidServiceDay(day) || day > today {
		return types.Date{}, false, validate.NewRequestError(errors.New("completedDate must be a valid date no later than today"), http.StatusBadRequest)
	}
	return r.Complete(ctx, gid, id, date)
}

// Complete sets only the completion date, conditional on ownership and an empty
// date. A false result returns the date already recorded by another writer.
func (r *MaintenanceEntryRepository) Complete(ctx context.Context, gid, id uuid.UUID, date types.Date) (types.Date, bool, error) {
	return r.complete(ctx, gid, id, date, nil)
}

// CompleteDue completes unlinked work only if it is still due under the storage lock.
func (r *MaintenanceEntryRepository) CompleteDue(ctx context.Context, gid, id uuid.UUID, now time.Time) error {
	_, changed, err := r.complete(ctx, gid, id, types.Date{}, &now)
	if ent.IsNotFound(err) || errors.Is(err, ErrStructuredMaintenance) || errors.Is(err, ErrBookedMaintenance) || err == nil && !changed {
		return ErrInboxStale
	}
	return err
}

func (r *MaintenanceEntryRepository) complete(ctx context.Context, gid, id uuid.UUID, date types.Date, clock *time.Time) (types.Date, bool, error) {
	if clock == nil && date.Time().IsZero() {
		return types.Date{}, false, validate.NewRequestError(errors.New("completion date is required"), http.StatusBadRequest)
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return types.Date{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if clock != nil {
		date, err = (&InboxRepository{db: tx.Client()}).DueMaintenance(ctx, gid, id, *clock)
		if err != nil {
			return types.Date{}, false, err
		}
	}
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
