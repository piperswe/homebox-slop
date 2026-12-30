package repo

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
)

// DefaultSeedLocations are the starter locations of a new personal collection.
func DefaultSeedLocations() []EntityCreate {
	names := []string{"Living Room", "Garage", "Kitchen", "Bedroom", "Bathroom", "Office", "Attic", "Basement"}
	out := make([]EntityCreate, len(names))
	for i, name := range names {
		out[i] = EntityCreate{Name: name}
	}
	return out
}

// DefaultSeedTags are the starter tags of a new personal collection.
func DefaultSeedTags() []TagCreate {
	names := []string{"Appliances", "IOT", "Electronics", "Servers", "General", "Important"}
	out := make([]TagCreate, len(names))
	for i, name := range names {
		out[i] = TagCreate{Name: name}
	}
	return out
}

// SeedQuerier is the part of *sql.DB and *sql.Tx the seed check reads through.
type SeedQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// pristineSeedChecks compare contents as well as counts. Registration may
// have created only some defaults, and migrated collections use translation
// keys for type names. Each query returns a name and whether that row is
// still exactly what registration wrote.
const (
	pristineSeedTypes = `SELECT CASE WHEN is_location THEN 'location type' ELSE 'item type' END,
		((is_location AND name IN ('Location','global.location')) OR (NOT is_location AND name IN ('Item','global.item')))
		AND COALESCE(description,'')='' AND COALESCE(icon,'')='' AND COALESCE(color,'')='' AND entity_type_default_template IS NULL
		FROM entity_types WHERE group_entity_types=$1`
	pristineSeedTags = `SELECT name, COALESCE(description,'')='' AND COALESCE(icon,'')='' AND COALESCE(color,'')=''
		AND NOT is_vehicle AND tag_children IS NULL FROM tags WHERE group_tags=$1`
	pristineSeedEntities = `SELECT name, COALESCE(description,'')='' AND COALESCE(notes,'')='' AND COALESCE(import_ref,'')=''
		AND quantity=1 AND asset_id=0 AND NOT insured AND NOT archived AND NOT sync_child_entity_locations
		AND entity_children IS NULL AND entity_location_entities IS NULL AND entity_type_entities IS NOT NULL
		AND COALESCE(serial_number,'')='' AND COALESCE(model_number,'')='' AND COALESCE(manufacturer,'')=''
		AND COALESCE(ai_description,'')='' AND COALESCE(product_barcode,'')=''
		AND NOT lifetime_warranty AND NOT notify_warranty_expiration AND warranty_expires IS NULL AND COALESCE(warranty_details,'')=''
		AND purchase_date IS NULL AND purchase_price=0 AND COALESCE(purchase_from,'')='' AND NOT garage_purchase_price_known
		AND estimated_market_value IS NULL AND estimated_market_value_date IS NULL AND COALESCE(estimated_market_value_justification,'')=''
		AND sold_date IS NULL AND sold_price=0 AND COALESCE(sold_to,'')='' AND COALESCE(sold_notes,'')='' AND NOT garage_sale_price_known
		AND garage_disposition_kind='' AND garage_disposition_precision='' AND garage_disposition_date='' AND garage_disposition_notes=''
		FROM entities WHERE group_entities=$1`
)

// CheckPristineSeed reports whether every entity type, tag and entity of a
// collection is still a starter row exactly as registration wrote it. One
// item, one renamed location or one allocated asset ID makes it false. A
// collection with none of those rows is pristine.
//
// lock adds FOR UPDATE, for a caller on PostgreSQL that goes on to replace
// the rows in the same transaction.
func CheckPristineSeed(ctx context.Context, db SeedQuerier, gid uuid.UUID, lock bool) (bool, error) {
	locations, tags := map[string]bool{}, map[string]bool{}
	for _, v := range DefaultSeedLocations() {
		locations[v.Name] = true
	}
	for _, v := range DefaultSeedTags() {
		tags[v.Name] = true
	}
	checks := []struct {
		query string
		names map[string]bool
	}{
		{pristineSeedTypes, map[string]bool{"location type": true, "item type": true}},
		{pristineSeedTags, tags},
		{pristineSeedEntities, locations},
	}
	for _, check := range checks {
		query := check.query
		if lock {
			query += " FOR UPDATE"
		}
		ok, err := checkSeedRows(ctx, db, query, gid, check.names)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func checkSeedRows(ctx context.Context, db SeedQuerier, query string, gid uuid.UUID, names map[string]bool) (bool, error) {
	rows, err := db.QueryContext(ctx, query, gid.String())
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var pristine bool
		if err := rows.Scan(&name, &pristine); err != nil {
			return false, err
		}
		if !pristine || !names[name] {
			return false, nil
		}
		delete(names, name)
	}
	return true, rows.Err()
}

// IsPristineSeed reports whether the collection still holds only what
// registration put there, which is one of the conditions for restoring an
// archive into it. Housekeeping that would change a starter row, such as
// allocating asset IDs at startup, leaves such a collection alone.
func (r *GroupRepository) IsPristineSeed(ctx context.Context, gid uuid.UUID) (bool, error) {
	return CheckPristineSeed(ctx, r.db.Sql(), gid, false)
}
