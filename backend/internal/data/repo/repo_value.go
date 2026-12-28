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
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// ValueRepository serves the Value page: what each item would sell for, and
// how the collection's total has changed.
type ValueRepository struct {
	db *ent.Client
}

type (
	// ValueItem is an item that is neither archived nor sold. Value covers the
	// whole record, and is nil when the item has no estimate. WithSubItems is
	// present when the item has at least one active descendant.
	ValueItem struct {
		ID           uuid.UUID          `json:"id"`
		Name         string             `json:"name"`
		Quantity     float64            `json:"quantity"`
		Value        *float64           `json:"value"                  extensions:"x-nullable"`
		AsOf         types.Date         `json:"asOf"`
		LocationID   *uuid.UUID         `json:"locationId,omitempty"   extensions:"x-nullable,x-omitempty"`
		TagIDs       []uuid.UUID        `json:"tagIds"`
		WithSubItems *ValueSubItemTotal `json:"withSubItems,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	// ValueSubItemTotal sums known estimates for the item and all its active
	// descendants. Value is nil if none of those records has an estimate.
	ValueSubItemTotal struct {
		Value *float64 `json:"value" extensions:"x-nullable"`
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

	// ValueSnapshot is one point of the valuation history.
	ValueSnapshot struct {
		Date      string   `json:"date"`
		Total     float64  `json:"total"`
		Household *float64 `json:"household" extensions:"x-nullable"`
		ItemCount int      `json:"itemCount"`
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
		})
	}
	return report, nil
}

// inventory is Report without the history.
func (r *ValueRepository) inventory(ctx context.Context, gid uuid.UUID) (ValueReport, error) {
	report := ValueReport{Items: []ValueItem{}, Locations: []ValueLocation{}, Tags: []ValueTag{}}

	var err error
	report.Tags, err = vehicleClassificationTags(ctx, r.db, gid)
	if err != nil {
		return report, err
	}

	// One load of the whole tree, so no item needs a query of its own.
	entities, err := r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		WithEntityType().
		WithParent().
		WithLocation().
		WithTag().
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
		// A year below 100 is the old way of writing "no date".
		if itemLifecycle(e) != garage.Active {
			continue
		}
		item := ValueItem{
			ID:       e.ID,
			Name:     e.Name,
			Quantity: e.Quantity,
			Value:    e.EstimatedMarketValue,
			AsOf:     types.DateFromDBTime(e.EstimatedMarketValueDate),
			TagIDs:   make([]uuid.UUID, 0, len(e.Edges.Tag)),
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
		}
		report.Items = append(report.Items, item)
	}
	addValueSubItemTotals(report.Items, byID)
	return report, nil
}

func isValueLocation(e *ent.Entity) bool {
	return e.Edges.EntityType != nil && e.Edges.EntityType.IsLocation
}

func (total *ValueSubItemTotal) add(value *float64) {
	if value == nil {
		return
	}
	if total.Value == nil {
		total.Value = new(float64)
	}
	*total.Value += *value
}

func addValueSubItemTotals(items []ValueItem, byID map[uuid.UUID]*ent.Entity) {
	totals := make(map[uuid.UUID]*ValueSubItemTotal)
	for _, item := range items {
		// Walk through inactive items as well. Only the active records in items
		// contribute estimates. Follow structural parents even when a child has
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
				total = &ValueSubItemTotal{}
				totals[ancestor.ID] = total
			}
			total.add(item.Value)
			parent = ancestor.Edges.Parent
		}
	}
	for i := range items {
		item := &items[i]
		if total := totals[item.ID]; total != nil {
			total.add(item.Value)
			item.WithSubItems = total
		}
	}
}

// Totals sums items the way the Value page's summary cards do.
func Totals(items []ValueItem, tags []ValueTag) ValueTotals {
	vehicles := vehicleTagIDs(tags)
	out := ValueTotals{ItemCount: len(items)}
	for _, item := range items {
		if item.Value == nil {
			continue
		}
		out.ValuedCount++
		out.Total += *item.Value
		isVehicle := false
		for _, id := range item.TagIDs {
			isVehicle = isVehicle || vehicles[id]
		}
		if isVehicle {
			out.Vehicles += *item.Value
		} else {
			out.Household += *item.Value
		}
	}
	return out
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
func (r *ValueRepository) RecordMonthly(ctx context.Context, gid uuid.UUID, now time.Time) error {
	report, err := r.inventory(ctx, gid)
	if err != nil {
		return err
	}
	totals := Totals(report.Items, report.Tags)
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
				Where(valuesnapshot.GroupID(gid), valuesnapshot.DateHasPrefix(month), valuesnapshot.Automatic(true)).
				Order(ent.Desc(valuesnapshot.FieldDate)).
				First(ctx)
		}
		switch {
		case ent.IsNotFound(err):
			return tx.ValueSnapshot.Create().
				SetGroupID(gid).SetDate(today).SetTotal(totals.Total).
				SetHousehold(totals.Household).SetItemCount(totals.ItemCount).
				SetAutomatic(true).
				Exec(ctx)
		case err != nil:
			return err
		case !row.Automatic:
			return nil
		}
		return row.Update().
			SetDate(today).SetTotal(totals.Total).
			SetHousehold(totals.Household).SetItemCount(totals.ItemCount).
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
