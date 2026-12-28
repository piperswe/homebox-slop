package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponentpriorusage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

const wheelDistanceMeasure = "distance"

type WheelStartingDistance struct {
	Value    string `json:"value"`
	Unit     string `json:"unit"`
	Complete bool   `json:"complete"`
}

type WheelItemInput struct {
	ServiceCommand
	garage.WheelSpec
	// Older clients may echo recorded warranty facts. Only coverage commands can
	// introduce new warranty terms.
	WarrantyDistance *string                `json:"warrantyDistance,omitempty" extensions:"x-nullable,x-omitempty"`
	WarrantyUnit     *string                `json:"warrantyUnit,omitempty"     extensions:"x-nullable,x-omitempty"`
	WarrantyMonths   *int                   `json:"warrantyMonths,omitempty"   extensions:"x-nullable,x-omitempty"`
	WarrantyNotes    *string                `json:"warrantyNotes,omitempty"    extensions:"x-nullable,x-omitempty"`
	StartingDistance *WheelStartingDistance `json:"startingDistance,omitempty" extensions:"x-nullable,x-omitempty"`
}

// MarshalJSON includes warranty facts supplied by Go callers in the same wire
// fields as JSON callers, so both are covered by command receipt comparison.
func (in WheelItemInput) MarshalJSON() ([]byte, error) {
	type wire WheelItemInput
	out := wire(in)
	out.WarrantyDistance = wheelWarrantyValue(in.WarrantyDistance, in.WheelSpec.WarrantyDistance)
	out.WarrantyUnit = wheelWarrantyValue(in.WarrantyUnit, in.WheelSpec.WarrantyUnit)
	out.WarrantyMonths = wheelWarrantyValue(in.WarrantyMonths, in.WheelSpec.WarrantyMonths)
	out.WarrantyNotes = wheelWarrantyValue(in.WarrantyNotes, in.WheelSpec.WarrantyNotes)
	return json.Marshal(out)
}

func wheelWarrantyValue[T comparable](posted *T, embedded T) *T {
	var zero T
	if posted == nil && embedded != zero {
		return &embedded
	}
	return posted
}

type WheelItemView struct {
	garage.WheelSpec
	ItemID           uuid.UUID              `json:"itemId"`
	Name             string                 `json:"name"`
	Revision         int                    `json:"revision"`
	Lifecycle        garage.Lifecycle       `json:"lifecycle"`
	Storage          *VehicleLocation       `json:"storage,omitempty"          extensions:"x-nullable,x-omitempty"`
	StartingDistance *WheelStartingDistance `json:"startingDistance,omitempty" extensions:"x-nullable,x-omitempty"`
}

func wheelItems(db *ent.Client, gid uuid.UUID) *ent.GarageWheelItemQuery {
	return db.GarageWheelItem.Query().Where(garagewheelitem.HasItemWith(entity.HasGroupWith(group.ID(gid))))
}

func readWheelSpec(row *ent.GarageWheelItem) garage.WheelSpec {
	positions := []string{}
	if row.Coverage != "" {
		positions = strings.Split(row.Coverage, ",")
	}
	return garage.WheelSpec{
		Kind: row.Kind, Layout: row.Layout, Positions: positions, Size: row.Size, RearSize: row.RearSize,
		Construction: row.Construction, LoadRating: row.LoadRating, SpeedRating: row.SpeedRating,
		ManufactureCode: row.ManufactureCode, ManufacturedOn: row.ManufacturedOn, Direction: row.Direction,
		BreakInDistance: row.BreakInDistance, BreakInUnit: row.BreakInUnit,
		WarrantyDistance: row.WarrantyDistance, WarrantyUnit: row.WarrantyUnit,
		WarrantyMonths: row.WarrantyMonths, WarrantyNotes: row.WarrantyNotes,
	}
}

func (r *GarageRepository) WheelItem(ctx context.Context, gid, id uuid.UUID) (*WheelItemView, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := assertEntityInGroup(ctx, tx.Entity, gid, id); err != nil {
		return nil, err
	}
	row, err := wheelViewQuery(tx.Client(), gid).Where(garagewheelitem.ItemID(id)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view, err := wheelItemView(ctx, tx.Client(), row)
	if err != nil {
		return nil, err
	}
	prior, err := wheelPriorUsages(ctx, tx.Client(), []uuid.UUID{id})
	view.StartingDistance = prior[id]
	return &view, err
}

func wheelViewQuery(db *ent.Client, gid uuid.UUID) *ent.GarageWheelItemQuery {
	return wheelItems(db, gid).WithItem(func(q *ent.EntityQuery) {
		q.WithLocation(validLocationOverride(gid)).WithParent(func(q *ent.EntityQuery) { q.WithEntityType() })
	})
}

func wheelItemView(ctx context.Context, db *ent.Client, row *ent.GarageWheelItem) (WheelItemView, error) {
	item := row.Edges.Item
	view := WheelItemView{WheelSpec: readWheelSpec(row), ItemID: row.ItemID, Name: item.Name,
		Revision: row.Revision, Lifecycle: itemLifecycle(item)}
	location, err := resolveEntityLocation(ctx, db.Entity, item)
	if location != nil {
		view.Storage = &VehicleLocation{ID: location.ID, Name: location.Name}
	}
	return view, err
}

func wheelPriorUsages(ctx context.Context, db *ent.Client, ids []uuid.UUID) (map[uuid.UUID]*WheelStartingDistance, error) {
	rows, err := db.GarageComponentPriorUsage.Query().Where(
		garagecomponentpriorusage.Measure(wheelDistanceMeasure), garagecomponentpriorusage.DimensionEQ(garagecomponentpriorusage.DimensionDistance),
		garagecomponentpriorusage.HasComponentWith(garagecomponent.PartIDIn(ids...)),
	).WithComponent().All(ctx)
	result := make(map[uuid.UUID]*WheelStartingDistance, len(rows))
	for _, row := range rows {
		result[row.Edges.Component.PartID] = &WheelStartingDistance{Value: row.RawValue, Unit: row.RawUnit, Complete: row.Complete}
	}
	return result, err
}

func (r *GarageRepository) SaveWheelItem(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, in WheelItemInput, now time.Time) (uuid.UUID, error) {
	db := tx.Client()
	item, err := serviceItem(ctx, db, gid, id)
	if err != nil {
		return uuid.Nil, err
	}
	vehicle, err := db.Entity.Query().Where(entity.ID(id), entity.HasVehicleProfile()).Exist(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if vehicle {
		return uuid.Nil, fmt.Errorf("%w: a vehicle profile cannot also identify a wheel component", garage.ErrInstallationInput)
	}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	old, err := wheelItems(db, gid).Where(garagewheelitem.ItemID(id)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	if err := checkReportedWheelWarranty(in, old); err != nil {
		return uuid.Nil, err
	}
	spec, err := garage.NormalizeWheelSpec(in.WheelSpec, today)
	if err != nil {
		return uuid.Nil, err
	}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkWheelSpecEdit(item, old, spec, in.ExpectedRevision, states); err != nil {
		return uuid.Nil, err
	}
	if err := writeWheelItem(ctx, tx, id, old, spec, now); err != nil {
		return uuid.Nil, err
	}
	if err := validateWheelInstallations(ctx, db, gid, states); err != nil {
		return uuid.Nil, err
	}
	if in.StartingDistance != nil {
		if err := saveWheelPriorUsage(ctx, tx, id, *in.StartingDistance, now); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

func checkReportedWheelWarranty(in WheelItemInput, old *ent.GarageWheelItem) error {
	if old == nil {
		old = &ent.GarageWheelItem{}
	}
	if warrantyFactChanged(in.WarrantyDistance, in.WheelSpec.WarrantyDistance, old.WarrantyDistance) ||
		warrantyFactChanged(in.WarrantyUnit, in.WheelSpec.WarrantyUnit, old.WarrantyUnit) ||
		warrantyFactChanged(in.WarrantyMonths, in.WheelSpec.WarrantyMonths, old.WarrantyMonths) ||
		warrantyFactChanged(in.WarrantyNotes, in.WheelSpec.WarrantyNotes, old.WarrantyNotes) {
		return fmt.Errorf("%w: update warranty terms in Garage Warranties", ErrOwnershipConflict)
	}
	return nil
}

func warrantyFactChanged[T comparable](submitted *T, embedded, stored T) bool {
	value := wheelWarrantyValue(submitted, embedded)
	return value != nil && *value != stored
}

func checkWheelSpecEdit(item *ent.Entity, old *ent.GarageWheelItem, spec garage.WheelSpec, revision int, states map[uuid.UUID]installationState) error {
	if old == nil {
		if itemLifecycle(item) != garage.Active {
			return fmt.Errorf("%w: choose an active inventory item to track", garage.ErrInstallationConflict)
		}
		return checkServiceRevision(0, revision)
	}
	if err := checkServiceRevision(old.Revision, revision); err != nil {
		return err
	}
	if old.Kind != spec.Kind {
		return fmt.Errorf("%w: wheel item kind stays with its physical identity", garage.ErrInstallationConflict)
	}
	if old.Layout != spec.Layout || !slices.Equal(readWheelSpec(old).Positions, spec.Positions) {
		for _, state := range states {
			if !state.Voided && (state.PartID == item.ID || state.HostID == item.ID) {
				return fmt.Errorf("%w: an installation already uses the set's layout and coverage", garage.ErrInstallationConflict)
			}
		}
	}
	return nil
}

func writeWheelItem(ctx context.Context, tx *ent.Tx, id uuid.UUID, old *ent.GarageWheelItem, spec garage.WheelSpec, now time.Time) error {
	if old == nil {
		create := tx.GarageWheelItem.Create().SetItemID(id).SetKind(spec.Kind).SetCreatedAt(now).SetUpdatedAt(now)
		setWheelSpec(create.Mutation(), spec)
		return create.Exec(ctx)
	}
	update := tx.GarageWheelItem.UpdateOneID(old.ID).AddRevision(1).SetUpdatedAt(now)
	setWheelSpec(update.Mutation(), spec)
	return update.Exec(ctx)
}

func setWheelSpec(m *ent.GarageWheelItemMutation, spec garage.WheelSpec) {
	m.SetLayout(spec.Layout)
	m.SetCoverage(strings.Join(spec.Positions, ","))
	m.SetSize(spec.Size)
	m.SetRearSize(spec.RearSize)
	m.SetConstruction(spec.Construction)
	m.SetLoadRating(spec.LoadRating)
	m.SetSpeedRating(spec.SpeedRating)
	m.SetManufactureCode(spec.ManufactureCode)
	m.SetManufacturedOn(spec.ManufacturedOn)
	m.SetDirection(spec.Direction)
	m.SetBreakInDistance(spec.BreakInDistance)
	m.SetBreakInUnit(spec.BreakInUnit)
}

func saveWheelPriorUsage(ctx context.Context, tx *ent.Tx, item uuid.UUID, prior WheelStartingDistance, now time.Time) error {
	if prior.Value != "" || prior.Unit != "" {
		if _, err := garage.NormalizeQuantity(prior.Value, prior.Unit, garage.Distance); err != nil {
			return err
		}
	}
	component, err := tx.GarageComponent.Query().Where(garagecomponent.PartID(item)).Only(ctx)
	if ent.IsNotFound(err) && prior.Value != "" {
		component, err = tx.GarageComponent.Create().SetPartID(item).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	}
	if ent.IsNotFound(err) && prior.Value == "" {
		return nil
	}
	if err != nil {
		return err
	}
	old, err := tx.GarageComponentPriorUsage.Query().Where(garagecomponentpriorusage.ComponentID(component.ID),
		garagecomponentpriorusage.Measure(wheelDistanceMeasure)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if old != nil && old.Dimension != garagecomponentpriorusage.DimensionDistance {
		return fmt.Errorf("%w: the component already uses the distance measure name for a different dimension", garage.ErrInstallationConflict)
	}
	if old != nil {
		if err := tx.GarageComponent.UpdateOneID(component.ID).AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
		if prior.Value == "" {
			return tx.GarageComponentPriorUsage.DeleteOneID(old.ID).Exec(ctx)
		}
		return old.Update().SetRawValue(prior.Value).SetRawUnit(prior.Unit).SetComplete(prior.Complete).SetUpdatedAt(now).Exec(ctx)
	}
	if prior.Value == "" {
		return nil
	}
	if err := tx.GarageComponent.UpdateOneID(component.ID).AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
		return err
	}
	return tx.GarageComponentPriorUsage.Create().SetComponentID(component.ID).SetMeasure(wheelDistanceMeasure).
		SetDimension(garagecomponentpriorusage.DimensionDistance).SetRawValue(prior.Value).SetRawUnit(prior.Unit).
		SetComplete(prior.Complete).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
}
