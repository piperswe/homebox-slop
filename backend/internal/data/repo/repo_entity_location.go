package repo

import (
	"context"
	"strings"

	"entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytemplate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// Two columns say where an entity lives. entity_children is containment; since
// 0.26 it was also the only source of location, which is why an item couldn't be
// a child of one item and stored somewhere else (#1688).
//
// entity_location_entities is a sparse override, only valid when the parent is a
// non-location entity. NULL means inherit from the parent chain, so an item in a
// location is still just parent=<location>, and the two never both claim one.

const (
	parentField   = "parentId"
	locationField = "locationId"
)

// resolveLocationOverride normalizes a (parent, location) pair. Returns what to
// persist; a uuid.Nil override means clear it. subjectID is Nil on create.
//
//   - no location: parent as given, override cleared (the old behavior)
//   - location, no parent or same-location parent: location becomes the parent
//   - location + parent item: override stored, the #1688 case
//   - location + a different location as parent: rejected, since both claim to
//     say where this lives and picking one silently loses data
func resolveLocationOverride(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) (parent, override uuid.UUID, err error) {
	if locationID == uuid.Nil {
		return parentID, uuid.Nil, nil
	}

	if locationID == subjectID {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField, "an entity cannot be its own location"),
		)
	}

	// One query, so a cross-group UUID can't be probed by the difference between
	// "not a location" and "not found".
	isLocation, err := c.Query().
		Where(
			entity.ID(locationID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true)),
		).
		Exist(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if !isLocation {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField, "location must reference an existing location in this group"),
		)
	}

	if parentID == uuid.Nil || parentID == locationID {
		return locationID, uuid.Nil, nil
	}

	parentIsLocation, err := c.Query().
		Where(
			entity.ID(parentID),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true)),
		).
		Exist(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if parentIsLocation {
		return uuid.Nil, uuid.Nil, validate.NewFieldErrors(
			validate.NewFieldError(locationField,
				"cannot set a location while the parent is a different location; move the entity by changing its parent instead"),
		)
	}

	return parentID, locationID, nil
}

// resolveMove is resolveLocationOverride for an entity that already exists, and
// so could be moved inside something it contains.
func resolveMove(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) (parent, override uuid.UUID, err error) {
	parent, override, err = resolveLocationOverride(ctx, c, gid, subjectID, parentID, locationID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := assertNoPlacementLoop(ctx, c, gid, subjectID, parent, override); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return parent, override, nil
}

// assertNoPlacementLoop rejects a parent or location that already sits, at any
// depth, inside the entity being moved. Such a loop has no root, so everything
// in it would drop out of the location tree. A Nil ID is skipped.
//
// A placement that isn't changing is skipped too: inventories saved before this
// check may contain loops, and their entities must stay editable.
func assertNoPlacementLoop(
	ctx context.Context,
	c *ent.EntityClient,
	gid, subjectID, parentID, locationID uuid.UUID,
) error {
	subject, err := c.Query().
		Where(entity.ID(subjectID), entity.HasGroupWith(group.ID(gid))).
		WithParent().
		WithLocation().
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil // nothing to move; the caller's scoped write matches no rows
	}
	if err != nil {
		return err
	}

	check := func(field string, targetID uuid.UUID, current *ent.Entity) error {
		if targetID == uuid.Nil || (current != nil && current.ID == targetID) {
			return nil
		}
		inside, err := isPlacedInside(ctx, c, gid, targetID, subjectID)
		if err != nil {
			return err
		}
		if inside {
			return validate.NewFieldErrors(
				validate.NewFieldError(field, "an entity cannot be placed inside itself or something it contains"),
			)
		}
		return nil
	}

	if err := check(parentField, parentID, subject.Edges.Parent); err != nil {
		return err
	}
	return check(locationField, locationID, subject.Edges.Location)
}

// isPlacedInside reports whether id is containerID or sits inside it, following
// both the parent and the location override of everything on the way up.
func isPlacedInside(ctx context.Context, c *ent.EntityClient, gid, id, containerID uuid.UUID) (bool, error) {
	seen := map[uuid.UUID]bool{id: true}
	for level := []uuid.UUID{id}; len(level) > 0; {
		if seen[containerID] {
			return true, nil
		}
		entities, err := c.Query().
			Where(entity.IDIn(level...), entity.HasGroupWith(group.ID(gid))).
			WithParent(func(q *ent.EntityQuery) { q.Where(entity.HasGroupWith(group.ID(gid))) }).
			WithLocation(validLocationOverride(gid)).
			All(ctx)
		if err != nil {
			return false, err
		}
		level = nil
		for _, e := range entities {
			for _, up := range []*ent.Entity{e.Edges.Parent, e.Edges.Location} {
				if up != nil && !seen[up.ID] {
					seen[up.ID] = true
					level = append(level, up.ID)
				}
			}
		}
	}
	return false, nil
}

// Location entities anchor the location tree, unlike ordinary item parents.
const entityTypeField = "entityTypeId"

func entityEdgeID(e *ent.Entity) uuid.UUID {
	if e == nil {
		return uuid.Nil
	}
	return e.ID
}

// Validate the normalized proposed placement and entity type in the same
// transaction as the mutation. Previously malformed locations can still be
// edited without making the placement worse, or repaired by moving them.
func validateLocationPlacement(ctx context.Context, db *ent.Client, gid, subjectID, typeID, parentID, overrideID uuid.UUID) error {
	wasLocation := false
	var current *ent.Entity
	if subjectID != uuid.Nil {
		var err error
		current, err = db.Entity.Query().Where(entity.ID(subjectID), entity.HasGroupWith(group.ID(gid))).
			WithEntityType().WithParent().WithLocation().Only(ctx)
		if err != nil {
			return err
		}
		wasLocation = current.Edges.EntityType != nil && current.Edges.EntityType.IsLocation
	}

	isLocation := wasLocation
	if typeID != uuid.Nil {
		typ, err := db.EntityType.Query().Where(entitytype.ID(typeID), entitytype.HasGroupWith(group.ID(gid))).Only(ctx)
		if err != nil {
			return err
		}
		isLocation = typ.IsLocation
	}
	if !isLocation {
		if wasLocation {
			return validateLocationTypeRemoval(ctx, db, gid, []uuid.UUID{subjectID})
		}
		return nil
	}
	if wasLocation && entityEdgeID(current.Edges.Parent) == parentID && entityEdgeID(current.Edges.Location) == overrideID {
		return nil
	}
	if overrideID != uuid.Nil {
		return validate.NewFieldErrors(validate.NewFieldError(locationField, "locations cannot have a separate location override"))
	}
	if parentID != uuid.Nil {
		parentIsLocation, err := db.Entity.Query().Where(entity.ID(parentID), entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true))).Exist(ctx)
		if err != nil {
			return err
		}
		if !parentIsLocation {
			return validate.NewFieldErrors(validate.NewFieldError(parentField, "locations can only have other locations as parents"))
		}
	}
	return nil
}

func validateLocationTypeRemoval(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	used, err := db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)),
		entity.Or(entity.HasParentWith(entity.IDIn(ids...)), entity.HasLocationWith(entity.IDIn(ids...)))).Exist(ctx)
	if err != nil {
		return err
	}
	if !used {
		used, err = db.EntityTemplate.Query().Where(entitytemplate.HasGroupWith(group.ID(gid)),
			entitytemplate.HasLocationWith(entity.IDIn(ids...))).Exist(ctx)
		if err != nil {
			return err
		}
	}
	if used {
		return validate.NewFieldErrors(validate.NewFieldError(entityTypeField,
			"move contained items and locations and remove location references before converting a location to an item"))
	}
	return nil
}

// PATCH omits unset fields rather than clearing them. Resolve the final
// placement once inside the write transaction so validation and persistence
// use the same normalized pair, matching items_update's move semantics.
type patchPlacement struct {
	parent, override uuid.UUID
}

func resolvePatchPlacement(ctx context.Context, db *ent.Client, gid, id uuid.UUID, patch EntityPatch) (patchPlacement, error) {
	if patch.ParentID == uuid.Nil && patch.LocationID == uuid.Nil && patch.EntityTypeID == uuid.Nil {
		return patchPlacement{}, nil
	}
	current, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		WithParent(func(q *ent.EntityQuery) { q.WithEntityType() }).WithLocation().Only(ctx)
	if err != nil {
		return patchPlacement{}, err
	}
	parent, override := entityEdgeID(current.Edges.Parent), entityEdgeID(current.Edges.Location)
	if patch.ParentID != uuid.Nil {
		parent = patch.ParentID
	}
	switch {
	case patch.LocationID != uuid.Nil:
		// A location-only move of an item directly in a location replaces
		// that parent. A nested item retains containment with an override.
		// Explicitly supplied parent/location pairs still must agree.
		if patch.ParentID == uuid.Nil && current.Edges.Parent != nil &&
			current.Edges.Parent.Edges.EntityType != nil && current.Edges.Parent.Edges.EntityType.IsLocation {
			parent = uuid.Nil
		}
		parent, override, err = resolveMove(ctx, db.Entity, gid, id, parent, patch.LocationID)
		if err != nil {
			return patchPlacement{}, err
		}
	case patch.ParentID != uuid.Nil:
		// An actual parent move follows the new container; reapplying the
		// same item parent preserves the existing explicit location.
		if parent != entityEdgeID(current.Edges.Parent) {
			override = uuid.Nil
		} else if current.Edges.Parent.Edges.EntityType != nil && current.Edges.Parent.Edges.EntityType.IsLocation {
			override = uuid.Nil
		}
		if err := assertNoPlacementLoop(ctx, db.Entity, gid, id, parent, override); err != nil {
			return patchPlacement{}, err
		}
	}
	if err := validateLocationPlacement(ctx, db, gid, id, patch.EntityTypeID, parent, override); err != nil {
		return patchPlacement{}, err
	}
	return patchPlacement{parent: parent, override: override}, nil
}

func validLocationOverride(gid uuid.UUID) func(*ent.EntityQuery) {
	return func(q *ent.EntityQuery) {
		q.Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(true))).WithEntityType()
	}
}

func hasResolvedLocationOverride(e *ent.Entity) bool {
	return e.Edges.Location != nil && e.Edges.Location.Edges.EntityType != nil && e.Edges.Location.Edges.EntityType.IsLocation
}

// resolveEntityLocation returns e's override if set, else the nearest location
// ancestor. Needs the Location and Parent edges loaded.
func resolveEntityLocation(ctx context.Context, c *ent.EntityClient, e *ent.Entity) (*EntitySummary, error) {
	if hasResolvedLocationOverride(e) {
		s := mapEntitySummary(e.Edges.Location)
		return &s, nil
	}
	return nearestLocationAncestor(ctx, c, e.Edges.Parent)
}

// effectiveLocationIn uses the same bounded resolver as the statistics and
// counts. The nested CTE is uncorrelated and can be computed once per query.
func effectiveLocationIn(gid uuid.UUID, ids []uuid.UUID) predicate.Entity {
	return func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			b.Ident(s.C(entity.FieldID)).WriteString(" IN (")
			writeEffectiveLocationCTE(b, gid)
			b.WriteString("SELECT item_id FROM effective_location WHERE location_id IN (")
			for i, id := range ids {
				if i > 0 {
					b.WriteString(", ")
				}
				b.Arg(id)
			}
			b.WriteString("))")
		}))
	}
}

func writeEffectiveLocationCTE(b *sql.Builder, gid uuid.UUID) {
	for i, part := range strings.Split(effectiveLocationCTE, "$1") {
		if i > 0 {
			b.Arg(gid)
		}
		b.WriteString(part)
	}
}

// inSubtree selects what is in a location and everything below it, or an item
// and everything nested in it.
func inSubtree(gid, id uuid.UUID, isLocation bool) predicate.Entity {
	return func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			b.Ident(s.C(entity.FieldID)).WriteString(" IN (")
			if isLocation {
				writeEffectiveLocationCTE(b, gid)
				b.WriteString(", ")
			} else {
				b.WriteString("WITH RECURSIVE ")
			}
			b.WriteString("subtree(id) AS (SELECT id FROM entities WHERE id = ").Arg(id).
				WriteString(" AND group_entities = ").Arg(gid)
			// UNION keeps each descendant once and terminates on legacy cycles.
			if isLocation {
				b.WriteString(`
					UNION
					SELECT child.id FROM subtree
					JOIN effective_location p ON p.location_id = subtree.id
					JOIN entities child ON child.id = p.item_id
					JOIN entity_types ct ON ct.id = child.entity_type_entities AND ct.is_location = true
					)
					SELECT p.item_id FROM effective_location p JOIN subtree ON subtree.id = p.location_id
				`)
			} else {
				b.WriteString(`
					UNION
					SELECT child.id FROM subtree
					CROSS JOIN entities child
					JOIN entity_types ct ON ct.id = child.entity_type_entities AND ct.is_location = false
					WHERE child.entity_children = subtree.id AND child.group_entities = `).Arg(gid).WriteString(") SELECT id FROM subtree")
			}
			b.WriteString(")")
		}))
	}
}

// entitySubtreeValue totals the owned items in a location and everything below
// it, or an item and everything nested in it.
func (r *EntityRepository) entitySubtreeValue(ctx context.Context, gid, id uuid.UUID, isLocation bool) (*ValueSum, error) {
	items, err := ownedItemValues(ctx, r.db.Entity, gid, inSubtree(gid, id, isLocation))
	if err != nil {
		return nil, err
	}
	return sumValues(items), nil
}

// clearChildLocationOverrides drops direct children's overrides so they go back
// to inheriting. Grandchildren are left alone — their override is their own
// parent's toggle to manage.
func clearChildLocationOverrides(ctx context.Context, c *ent.EntityClient, gid, parentID uuid.UUID) (int, error) {
	return c.Update().
		Where(
			entity.HasParentWith(entity.ID(parentID)),
			entity.HasGroupWith(group.ID(gid)),
			entity.HasLocation(),
		).
		ClearLocation().
		Save(ctx)
}

// reconcileChildLocationOverrides drops direct children's overrides when an
// entity's type becomes a location, since overrides are only valid under
// non-location parents.
func reconcileChildLocationOverrides(ctx context.Context, c *ent.EntityClient, tClient *ent.EntityTypeClient, gid, entityID, entityTypeID uuid.UUID) (int, error) {
	if entityTypeID == uuid.Nil {
		return 0, nil
	}
	isLocation, err := tClient.Query().
		Where(entitytype.ID(entityTypeID), entitytype.IsLocation(true)).
		Exist(ctx)
	if err != nil || !isLocation {
		return 0, err
	}
	return clearChildLocationOverrides(ctx, c, gid, entityID)
}

// effectiveLocationCTE resolves every entity's own override or nearest
// location ancestor, without inheriting an intermediate item's override.
// Scoped to one collection and bounded for corrupted legacy parent cycles.
// The following query may join effective_location(item_id, location_id).
//
// SQLite never reorders a CROSS JOIN, so it looks up each ancestor by its ID.
// With a plain JOIN it may read the whole collection for every placement
// instead, because an index on group_entities looks selective without ANALYZE.
// MATERIALIZED makes a query that reads the locations several times, such as
// one count for each location, work them out once.
// The override is a subquery in a CASE because PostgreSQL without statistics
// otherwise checks every override against the whole collection.
const effectiveLocationCTE = `
WITH RECURSIVE placement(item_id, ancestor_id, depth) AS (
	SELECT seed.id, COALESCE(seed.override_id, seed.entity_children), 0
	FROM (
		SELECT e.id, e.entity_children, CASE WHEN e.entity_location_entities IS NOT NULL THEN (
			SELECT override.id
			FROM entities override
			JOIN entity_types kind ON kind.id = override.entity_type_entities AND kind.is_location = true
			WHERE override.id = e.entity_location_entities AND override.group_entities = e.group_entities
		) END AS override_id
		FROM entities e
		WHERE e.group_entities = $1
	) seed
	WHERE COALESCE(seed.override_id, seed.entity_children) IS NOT NULL
	UNION ALL
	SELECT p.item_id, e.entity_children, p.depth + 1
	FROM placement p
	CROSS JOIN entities e
	JOIN entity_types et ON et.id = e.entity_type_entities AND et.is_location = false
	WHERE e.id = p.ancestor_id AND e.group_entities = $1 AND e.entity_children IS NOT NULL AND p.depth < 63
),
effective_location(item_id, location_id) AS MATERIALIZED (
	SELECT p.item_id, e.id
	FROM placement p
	CROSS JOIN entities e
	JOIN entity_types et ON et.id = e.entity_type_entities AND et.is_location = true
	WHERE e.id = p.ancestor_id AND e.group_entities = $1
)
`
