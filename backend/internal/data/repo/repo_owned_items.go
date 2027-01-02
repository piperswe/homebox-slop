package repo

import (
	"context"
	"database/sql"
	"math"
	"math/big"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

// This file is the one definition of what a collection owns and what it is
// worth. Home, Value, Insurance, the statistics, the location pages and MCP all
// take both from here, so that their totals and counts agree.

// ownedItems matches the items a collection still owns: not a location, not
// archived, not sold and not otherwise disposed of. itemLifecycle is the same
// rule for a loaded entity.
func ownedItems(gid uuid.UUID) predicate.Entity {
	return entity.And(
		entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		vehicleActivePredicate(),
	)
}

// itemValue is what a whole record is worth, never multiplied by its quantity:
// the market estimate, or else the purchase price. It is nil when neither is
// known. A purchase price of 0 is only known when it was marked as such; the
// column defaults to 0. fromPrice reports a value taken from the price.
func itemValue(estimate *float64, price float64, priceKnown bool) (value *float64, fromPrice bool) {
	switch {
	case estimate != nil:
		return estimate, false
	case price != 0 || priceKnown:
		return &price, true
	}
	return nil, false
}

func entityValue(e *ent.Entity) (value *float64, fromPrice bool) {
	return itemValue(e.EstimatedMarketValue, e.PurchasePrice, e.GaragePurchasePriceKnown)
}

// ValueSum adds amounts exactly and rounds once, when read. A total is thus the
// same on every page whatever order its items were added in. Add the items
// themselves, never subtotals that were already read. The frontend's exactSum
// gives the same results.
type ValueSum struct {
	total big.Float
	count int
}

// Enough bits to hold any sum of float64s without rounding.
const exactSumPrecision = 2200

// Add includes an amount. An unknown one, nil, adds nothing.
func (s *ValueSum) Add(value *float64) {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return
	}
	if s.count == 0 {
		s.total.SetPrec(exactSumPrecision)
	}
	s.count++
	s.total.Add(&s.total, new(big.Float).SetFloat64(*value))
}

// Float is the total, 0 when nothing was added.
func (s *ValueSum) Float() float64 {
	out, _ := s.total.Float64()
	return out
}

// known is the total, or nil when nothing with a value was added.
func (s *ValueSum) known() *float64 {
	if s.count == 0 {
		return nil
	}
	out := s.Float()
	return &out
}

// sumValues totals what the given records are worth.
func sumValues(items []*ent.Entity) *ValueSum {
	var sum ValueSum
	for _, item := range items {
		value, _ := entityValue(item)
		sum.Add(value)
	}
	return &sum
}

// Disposed reports a sale or another recorded disposition. Together with
// Archived it decides whether an item is still owned, see ownedItems.
func (e EntitySummary) Disposed() bool {
	return e.DispositionRecorded || garage.HasInventoryDate(e.SoldDate.Time())
}

// Disposed is EntitySummary.Disposed for a full record.
func (e EntityOut) Disposed() bool {
	return e.DispositionRecorded || garage.HasInventoryDate(e.SoldDate.Time())
}

// Value is what the record is worth, see itemValue.
func (e EntityOut) Value() *float64 {
	value, _ := itemValue(e.EstimatedMarketValue, e.PurchasePrice, e.PurchasePriceKnown)
	return value
}

// OwnedValue totals the listed items that were not disposed of. A list holds
// archived ones only when it was asked for them, so they do count. A location in
// it adds nothing, even one that still has a price from when it was an item.
// known is false when none of them has a known value.
func OwnedValue(items []EntitySummary) (total float64, known bool) {
	var sum ValueSum
	for _, item := range items {
		if !item.Disposed() && (item.EntityType == nil || !item.EntityType.IsLocation) {
			value, _ := itemValue(item.EstimatedMarketValue, item.PurchasePrice, item.PurchasePriceKnown)
			sum.Add(value)
		}
	}
	return sum.Float(), sum.known() != nil
}

// MatchingValue applies OwnedValue to the entire filtered listing without
// hydrating summaries, edges or attachments. Archived rows follow the filter.
func (r *EntityRepository) MatchingValue(ctx context.Context, gid uuid.UUID, q EntityQuery) (float64, bool, error) {
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return 0, false, err
	}
	return matchingValue(ctx, matches.query)
}

func matchingValue(ctx context.Context, query *ent.EntityQuery) (float64, bool, error) {
	rows, err := query.Clone().Where(
		entity.Not(vehicleDispositionPredicate()),
		entity.Not(entity.HasEntityTypeWith(entitytype.IsLocation(true))),
	).Select(entity.FieldPurchasePrice, entity.FieldEstimatedMarketValue, entity.FieldGaragePurchasePriceKnown).All(ctx)
	if err != nil {
		return 0, false, err
	}
	sum := sumValues(rows)
	return sum.Float(), sum.known() != nil, nil
}

// ownedItemValues loads the columns entityValue needs, and the name.
func ownedItemValues(ctx context.Context, db *ent.EntityClient, gid uuid.UUID, where ...predicate.Entity) ([]*ent.Entity, error) {
	return db.Query().
		Where(ownedItems(gid)).
		Where(where...).
		Select(entity.FieldName, entity.FieldPurchasePrice, entity.FieldEstimatedMarketValue, entity.FieldGaragePurchasePriceKnown).
		All(ctx)
}

// placement says where the entities of a collection are kept.
type placement struct {
	// location is each entity's effective location, see effectiveLocationCTE.
	// For a location that is the one around it. An entity without one is absent.
	location map[uuid.UUID]uuid.UUID
}

func loadPlacement(ctx context.Context, db *ent.Client, gid uuid.UUID) (placement, error) {
	p := placement{location: map[uuid.UUID]uuid.UUID{}}
	rows, err := db.Sql().QueryContext(ctx, effectiveLocationCTE+"SELECT item_id, location_id FROM effective_location", gid)
	if err != nil {
		return p, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, location uuid.UUID
		if err := rows.Scan(&id, &location); err != nil {
			return p, err
		}
		p.location[id] = location
	}
	return p, rows.Err()
}

// of is where an entity is kept, or nil when it has no location.
func (p placement) of(id uuid.UUID) *uuid.UUID {
	if location, ok := p.location[id]; ok {
		return &location
	}
	return nil
}

// locations lists every location of a collection with the one around it, archived ones too.
func (p placement) locations(ctx context.Context, db *ent.Client, gid uuid.UUID) ([]ValueLocation, error) {
	rows, err := db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(true))).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		Select(entity.FieldName).
		All(ctx)
	if err != nil {
		return []ValueLocation{}, err
	}
	out := make([]ValueLocation, 0, len(rows))
	for _, row := range rows {
		out = append(out, ValueLocation{ID: row.ID, ParentID: p.of(row.ID), Name: row.Name})
	}
	return out, nil
}

// ownedCounts returns how many owned item records each location holds, with
// everything in the locations inside it. A location that holds none is absent.
func (p placement) ownedCounts(ctx context.Context, db *ent.Client, gid uuid.UUID) (map[uuid.UUID]int, error) {
	ids, err := db.Entity.Query().Where(ownedItems(gid)).IDs(ctx)
	if err != nil {
		return nil, err
	}
	direct := map[uuid.UUID]int{}
	for _, id := range ids {
		if location, ok := p.location[id]; ok {
			direct[location]++
		}
	}
	return p.rollUpCounts(direct), nil
}

func (p placement) rollUpCounts(direct map[uuid.UUID]int) map[uuid.UUID]int {
	counts := make(map[uuid.UUID]int, len(direct))
	for location, n := range direct {
		// Locations can be nested to any depth. Only a loop, which old data may
		// contain, ends the walk early.
		seen := map[uuid.UUID]bool{}
		for cur, ok := location, true; ok && !seen[cur]; cur, ok = p.location[cur] {
			seen[cur] = true
			counts[cur] += n
		}
	}
	return counts
}

func (r *EntityRepository) ownedItemCounts(ctx context.Context, gid uuid.UUID) (map[uuid.UUID]int, error) {
	p, err := loadPlacement(ctx, r.db, gid)
	if err != nil {
		return nil, err
	}
	return p.ownedCounts(ctx, r.db, gid)
}

// setContainedItemCounts fills ContainedItemCount in for the locations in a list.
func (r *EntityRepository) setContainedItemCounts(ctx context.Context, gid uuid.UUID, list []EntitySummary) error {
	counts, err := r.ownedItemCounts(ctx, gid)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].EntityType == nil || !list[i].EntityType.IsLocation {
			continue
		}
		n := counts[list[i].ID]
		list[i].ContainedItemCount = &n
	}
	return nil
}

// setLocationCounts calculates direct quantity and owned descendant counts
// from the same placement. A sold item can still count toward direct quantity.
func (r *EntityRepository) setLocationCounts(ctx context.Context, gid uuid.UUID, items []EntitySummary) error {
	query := effectiveLocationCTE + `
		SELECT p.location_id, NULL, SUM(e.quantity),
			COUNT(CASE WHEN e.garage_disposition_kind = '' AND (e.sold_date IS NULL OR e.sold_date < $2) THEN 1 END)
		FROM effective_location p
		JOIN entities e ON e.id = p.item_id
		JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE e.archived = false AND et.is_location = false
		GROUP BY p.location_id
		UNION ALL
		SELECT p.item_id, p.location_id, 0, 0
		FROM effective_location p
		JOIN entities e ON e.id = p.item_id
		JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE et.is_location = true
	`
	rows, err := r.db.Sql().QueryContext(ctx, query, gid, firstInventoryDate)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	places := placement{location: map[uuid.UUID]uuid.UUID{}}
	quantities := map[uuid.UUID]float64{}
	direct := map[uuid.UUID]int{}
	for rows.Next() {
		var id uuid.UUID
		var parent uuid.NullUUID
		var quantity sql.NullFloat64
		var owned int
		if err := rows.Scan(&id, &parent, &quantity, &owned); err != nil {
			return err
		}
		if parent.Valid {
			places.location[id] = parent.UUID
		} else {
			quantities[id] = quantity.Float64
			if owned > 0 {
				direct[id] = owned
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	totals := places.rollUpCounts(direct)
	for i := range items {
		items[i].ItemCount = quantities[items[i].ID]
		if items[i].EntityType != nil && items[i].EntityType.IsLocation {
			items[i].ContainedItemCount = new(totals[items[i].ID])
		}
	}
	return nil
}
