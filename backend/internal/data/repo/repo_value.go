package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/valuesnapshot"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// ValueRepository serves the Value page: what each item is worth, and how the
// collection's total has changed.
type ValueRepository struct {
	db *ent.Client
}

type (
	// ValueItem is an item the collection owns, see ownedItems. Value covers the
	// whole record: the market estimate, or else the purchase price, as
	// ValueSource says. It is nil when neither is known. AsOf is the date of the
	// estimate. IsVehicle is set for Garage vehicles and for items with a tag
	// that counts as a vehicle, or a tag below one. WithSubItems is present when
	// the item has at least one active descendant.
	ValueItem struct {
		ID           uuid.UUID          `json:"id"`
		Name         string             `json:"name"`
		Quantity     float64            `json:"quantity"`
		Value        *float64           `json:"value"                  extensions:"x-nullable"`
		ValueSource  string             `json:"valueSource"            enums:"estimate,purchase_price,"`
		AsOf         types.Date         `json:"asOf"`
		LocationID   *uuid.UUID         `json:"locationId,omitempty"   extensions:"x-nullable,x-omitempty"`
		TagIDs       []uuid.UUID        `json:"tagIds"`
		IsVehicle    bool               `json:"isVehicle"`
		WithSubItems *ValueSubItemTotal `json:"withSubItems,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	// ValueSubItemTotal sums the known values of the item and all its active
	// descendants. Value is nil if none of those records has one.
	ValueSubItemTotal struct {
		Value                  *float64 `json:"value"                  extensions:"x-nullable"`
		IncludesPurchasePrices bool     `json:"includesPurchasePrices"`
	}

	ValueLocation struct {
		ID       uuid.UUID  `json:"id"`
		ParentID *uuid.UUID `json:"parentId,omitempty" extensions:"x-nullable,x-omitempty"`
		Name     string     `json:"name"`
	}

	ValueTag struct {
		ID        uuid.UUID  `json:"id"`
		ParentID  *uuid.UUID `json:"parentId,omitempty" extensions:"x-nullable,x-omitempty"`
		Name      string     `json:"name"`
		Color     string     `json:"color"`
		Icon      string     `json:"icon"`
		IsVehicle bool       `json:"isVehicle"`
	}

	// ValueSnapshot is one point of the valuation history. Basis says what its
	// figures mean, as the rule has changed and old points are kept as recorded:
	// "value" follows the same rule as ValueItem, "estimates" left out items
	// without a market estimate and counted untagged Garage vehicles as
	// household, and "imported" is not known. Estimated is the part of Total from
	// market estimates, which can be compared between the first two.
	ValueSnapshot struct {
		Date      string   `json:"date"`
		Total     float64  `json:"total"`
		Household *float64 `json:"household" extensions:"x-nullable"`
		ItemCount int      `json:"itemCount"`
		Estimated *float64 `json:"estimated" extensions:"x-nullable"`
		Basis     string   `json:"basis"     enums:"value,estimates,imported"`
	}

	// ValueSnapshotImport is a history point sent by a client. The figures are
	// pointers so that a missing one is rejected instead of being saved as 0.
	ValueSnapshotImport struct {
		Date      string   `json:"date"      validate:"required,datetime=2006-01-02"`
		Total     *float64 `json:"total"     validate:"required,gte=0"`
		Household *float64 `json:"household" validate:"omitempty,gte=0"              extensions:"x-nullable"`
		ItemCount *int     `json:"itemCount" validate:"required,gte=0"`
	}

	ValueReport struct {
		Items     []ValueItem     `json:"items"`
		Locations []ValueLocation `json:"locations"`
		Tags      []ValueTag      `json:"tags"`
		History   []ValueSnapshot `json:"history"`
	}

	ValueTotals struct {
		Total       float64
		Household   float64
		Vehicles    float64
		Estimated   float64 // the part of Total from market estimates
		ItemCount   int
		ValuedCount int
	}
)

// Report returns everything the Value page shows, with history oldest first.
func (r *ValueRepository) Report(ctx context.Context, gid uuid.UUID) (ValueReport, error) {
	report, err := r.inventory(ctx, gid)
	if err != nil {
		return ValueReport{}, err
	}

	rows, err := r.db.ValueSnapshot.Query().
		Where(valuesnapshot.GroupID(gid)).
		Order(ent.Asc(valuesnapshot.FieldDate)).
		All(ctx)
	if err != nil {
		return ValueReport{}, err
	}
	report.History = make([]ValueSnapshot, 0, len(rows))
	for _, s := range rows {
		report.History = append(report.History, ValueSnapshot{
			Date: s.Date, Total: s.Total, Household: s.Household, ItemCount: s.ItemCount,
			Estimated: s.Estimated, Basis: snapshotBasis(s),
		})
	}
	return report, nil
}

const (
	valueFromEstimate = "estimate"
	valueFromPrice    = "purchase_price"

	basisValue     = "value"
	basisEstimates = "estimates"
	basisImported  = "imported"
)

func snapshotBasis(s *ent.ValueSnapshot) string {
	switch {
	case s.IncludesPurchasePrices:
		return basisValue
	case s.Estimated != nil:
		return basisEstimates
	}
	return basisImported
}

// inventory is Report without the history.
func (r *ValueRepository) inventory(ctx context.Context, gid uuid.UUID) (ValueReport, error) {
	report := ValueReport{Items: []ValueItem{}, Locations: []ValueLocation{}, Tags: []ValueTag{}}

	var err error
	report.Tags, err = vehicleClassificationTags(ctx, r.db, gid)
	if err != nil {
		return report, err
	}

	vehicleTags := vehicleTagIDs(report.Tags)

	// One load of the whole tree, so no item needs a query of its own.
	entities, err := r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		WithEntityType().
		WithParent().
		WithLocation().
		WithTag().
		WithVehicleProfile(func(q *ent.VehicleProfileQuery) { q.Select(vehicleprofile.FieldID) }).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		All(ctx)
	if err != nil {
		return report, err
	}
	byID := make(map[uuid.UUID]*ent.Entity, len(entities))
	for _, e := range entities {
		byID[e.ID] = e
	}
	// The same walk as nearestLocationAncestor, over the loaded entities.
	ancestorLocation := func(e *ent.Entity) *uuid.UUID {
		parent := e.Edges.Parent
		for depth := 0; parent != nil && depth < maxAncestorDepth; depth++ {
			cur, ok := byID[parent.ID]
			if !ok {
				return nil
			}
			if isValueLocation(cur) {
				return &cur.ID
			}
			parent = cur.Edges.Parent
		}
		return nil
	}

	for _, e := range entities {
		if isValueLocation(e) {
			report.Locations = append(report.Locations, ValueLocation{ID: e.ID, ParentID: ancestorLocation(e), Name: e.Name})
			continue
		}
		// The same scope as ownedItems. Everything is loaded, as items that are
		// gone can still connect the ones that are left.
		if itemLifecycle(e) != garage.Active {
			continue
		}
		value, fromPrice := entityValue(e)
		item := ValueItem{
			ID:        e.ID,
			Name:      e.Name,
			Quantity:  e.Quantity,
			Value:     value,
			TagIDs:    make([]uuid.UUID, 0, len(e.Edges.Tag)),
			IsVehicle: e.Edges.VehicleProfile != nil,
		}
		switch {
		case fromPrice:
			item.ValueSource = valueFromPrice
		case value != nil:
			item.ValueSource = valueFromEstimate
			item.AsOf = types.DateFromDBTime(e.EstimatedMarketValueDate)
		}
		// As in EntityRepository.Tree, an override only counts while its target
		// is still a location in this collection.
		item.LocationID = ancestorLocation(e)
		if l := e.Edges.Location; l != nil {
			if target, ok := byID[l.ID]; ok && isValueLocation(target) {
				item.LocationID = &target.ID
			}
		}
		for _, t := range e.Edges.Tag {
			item.TagIDs = append(item.TagIDs, t.ID)
			item.IsVehicle = item.IsVehicle || vehicleTags[t.ID]
		}
		report.Items = append(report.Items, item)
	}
	addValueSubItemTotals(report.Items, byID)
	return report, nil
}

func isValueLocation(e *ent.Entity) bool {
	return e.Edges.EntityType != nil && e.Edges.EntityType.IsLocation
}

func addValueSubItemTotals(items []ValueItem, byID map[uuid.UUID]*ent.Entity) {
	type subItems struct {
		sum       ValueSum
		fromPrice bool
	}
	totals := make(map[uuid.UUID]*subItems)
	for _, item := range items {
		// Walk through inactive items as well. Only the active records in items
		// contribute values. Follow structural parents even when a child has
		// a location override, and stop at locations or legacy cycles.
		seen := map[uuid.UUID]bool{item.ID: true}
		for parent := byID[item.ID].Edges.Parent; parent != nil; {
			ancestor := byID[parent.ID]
			if ancestor == nil || isValueLocation(ancestor) || seen[ancestor.ID] {
				break
			}
			seen[ancestor.ID] = true
			total := totals[ancestor.ID]
			if total == nil {
				total = &subItems{}
				totals[ancestor.ID] = total
			}
			total.sum.Add(item.Value)
			total.fromPrice = total.fromPrice || item.ValueSource == valueFromPrice
			parent = ancestor.Edges.Parent
		}
	}
	for i := range items {
		item := &items[i]
		if total := totals[item.ID]; total != nil {
			total.sum.Add(item.Value)
			item.WithSubItems = &ValueSubItemTotal{
				Value:                  total.sum.known(),
				IncludesPurchasePrices: total.fromPrice || item.ValueSource == valueFromPrice,
			}
		}
	}
}

// Totals sums items the way the Value page's summary cards do.
func Totals(items []ValueItem) ValueTotals {
	var total, household, vehicles, estimated ValueSum
	for _, item := range items {
		total.Add(item.Value)
		if item.IsVehicle {
			vehicles.Add(item.Value)
		} else {
			household.Add(item.Value)
		}
		if item.ValueSource == valueFromEstimate {
			estimated.Add(item.Value)
		}
	}
	return ValueTotals{
		Total: total.Float(), Household: household.Float(), Vehicles: vehicles.Float(), Estimated: estimated.Float(),
		ItemCount: len(items), ValuedCount: total.count,
	}
}

// ImportSnapshot writes a history point, replacing any on the same date. The
// daily task never changes an imported point.
func (r *ValueRepository) ImportSnapshot(ctx context.Context, gid uuid.UUID, s ValueSnapshot) error {
	return r.withTx(ctx, func(tx *ent.Tx) error {
		// Replaced, not updated: a new row ID keeps this point safe from the
		// clean-up of a backup import that added the old one and then failed.
		if _, err := tx.ValueSnapshot.Delete().
			Where(valuesnapshot.GroupID(gid), valuesnapshot.Date(s.Date)).
			Exec(ctx); err != nil {
			return err
		}
		return tx.ValueSnapshot.Create().
			SetGroupID(gid).SetDate(s.Date).SetTotal(s.Total).
			SetNillableHousehold(s.Household).SetItemCount(s.ItemCount).
			Exec(ctx)
	})
}

// DeleteSnapshot removes the history point on a date and reports whether there
// was one.
func (r *ValueRepository) DeleteSnapshot(ctx context.Context, gid uuid.UUID, date string) (bool, error) {
	n, err := r.db.ValueSnapshot.Delete().
		Where(valuesnapshot.GroupID(gid), valuesnapshot.Date(date)).
		Exec(ctx)
	return n > 0, err
}

// RecordMonthly keeps one automatic history point per month up to date. A
// collection with nothing valued records nothing.
//
// Points recorded before purchase prices were included are left as they are, so
// the month of the change ends up with one of each. An old point dated today
// stays too, and the next day's run adds the new one.
func (r *ValueRepository) RecordMonthly(ctx context.Context, gid uuid.UUID, now time.Time) error {
	report, err := r.inventory(ctx, gid)
	if err != nil {
		return err
	}
	totals := Totals(report.Items)
	if totals.ValuedCount == 0 {
		return nil
	}
	today := now.UTC().Format(time.DateOnly)
	month := now.UTC().Format("2006-01-")

	return r.withTx(ctx, func(tx *ent.Tx) error {
		row, err := tx.ValueSnapshot.Query().
			Where(valuesnapshot.GroupID(gid), valuesnapshot.Date(today)).
			Only(ctx)
		if ent.IsNotFound(err) {
			row, err = tx.ValueSnapshot.Query().
				Where(valuesnapshot.GroupID(gid), valuesnapshot.DateHasPrefix(month),
					valuesnapshot.Automatic(true), valuesnapshot.IncludesPurchasePrices(true)).
				Order(ent.Desc(valuesnapshot.FieldDate)).
				First(ctx)
		}
		switch {
		case ent.IsNotFound(err):
			return tx.ValueSnapshot.Create().
				SetGroupID(gid).SetDate(today).SetTotal(totals.Total).
				SetHousehold(totals.Household).SetItemCount(totals.ItemCount).
				SetEstimated(totals.Estimated).SetIncludesPurchasePrices(true).
				SetAutomatic(true).
				Exec(ctx)
		case err != nil:
			return err
		case !row.Automatic || !row.IncludesPurchasePrices:
			return nil
		}
		return row.Update().
			SetDate(today).SetTotal(totals.Total).
			SetHousehold(totals.Household).SetItemCount(totals.ItemCount).
			SetEstimated(totals.Estimated).
			Exec(ctx)
	})
}

func (r *ValueRepository) withTx(ctx context.Context, fn func(*ent.Tx) error) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
