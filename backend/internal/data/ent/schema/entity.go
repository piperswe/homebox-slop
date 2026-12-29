package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// Entity holds the schema definition for the Entity entity.
type Entity struct {
	ent.Schema
}

func (Entity) Mixin() []ent.Mixin {
	return []ent.Mixin{
		searchFoldMixin{table: "entities"},
		mixins.BaseMixin{},
		mixins.DetailsMixin{},
		GroupMixin{ref: "entities"},
	}
}

func (Entity) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name"),
		index.Fields("manufacturer"),
		index.Fields("model_number"),
		index.Fields("serial_number"),
		index.Fields("archived"),
		index.Fields("asset_id"),
		index.Fields("product_barcode"),
	}
}

// Fields of the Entity.
func (Entity) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"entities_garage_disposition_kind_check":      "garage_disposition_kind IN ('', 'sale', 'gift', 'other', 'unknown')",
		"entities_garage_disposition_precision_check": "garage_disposition_precision IN ('', 'day', 'month', 'year', 'unknown')",
		"entities_garage_disposition_date_check":      "((garage_disposition_precision IN ('', 'unknown') AND garage_disposition_date = '') OR (substr(garage_disposition_date, 1, 4) BETWEEN '0100' AND '9999' AND length(garage_disposition_date) = CASE garage_disposition_precision WHEN 'day' THEN 10 WHEN 'month' THEN 7 WHEN 'year' THEN 4 END))",
		"entities_garage_disposition_notes_check":     "length(garage_disposition_notes) <= 1000 AND ((garage_disposition_kind = '' AND garage_disposition_precision = '' AND garage_disposition_notes = '') OR (garage_disposition_kind <> '' AND garage_disposition_precision <> '' AND ((garage_disposition_kind = 'sale' AND garage_disposition_precision = 'day' AND sold_date IS NOT NULL) OR ((garage_disposition_kind <> 'sale' OR garage_disposition_precision <> 'day') AND sold_date IS NULL))))",
	})}
}

func (Entity) Fields() []ent.Field {
	return []ent.Field{
		field.String("import_ref").
			Optional().
			MaxLen(100),
		field.String("notes").
			MaxLen(1000).
			Optional(),
		field.Float("quantity").
			Default(1),
		field.Bool("insured").
			Default(false),
		field.Bool("archived").
			Default(false),
		field.Int64("asset_id").
			Default(0),
		field.Bool("sync_child_entity_locations").
			Default(false),

		// ------------------------------------
		// item identification
		field.String("serial_number").
			MaxLen(255).
			Optional(),
		field.String("model_number").
			MaxLen(255).
			Optional(),
		field.String("manufacturer").
			MaxLen(255).
			Optional(),
		// Canonical GTIN digits (see pkgs/gtin). Text, so leading zeros survive.
		field.String("product_barcode").
			Default("").
			MaxLen(64),
		// Written only by enrichment. A person can clear it and cannot edit it.
		// The limit is 20,000 characters (repo.MaxAIDescriptionRunes); ent's
		// MaxLen counts bytes, so this is that many 4-byte runes.
		field.Text("ai_description").
			Default("").
			MaxLen(80000),

		// ------------------------------------
		// Item Warranty
		field.Bool("lifetime_warranty").
			Default(false),
		field.Time("warranty_expires").
			Optional(),
		field.Text("warranty_details").
			MaxLen(1000).
			Optional(),
		field.Bool("notify_warranty_expiration").
			Default(false),

		// ------------------------------------
		// item purchase
		field.Time("purchase_date").
			Optional(),
		field.String("purchase_from").
			Optional(),
		field.Float("purchase_price").
			Default(0),
		field.Bool("garage_purchase_price_known").Default(false),
		field.Bool("merge_values_transferred").Default(false).StructTag(`json:"-"`),

		// ------------------------------------
		// Estimated Used-Market Value
		field.Float("estimated_market_value").
			Optional().
			Nillable(),
		field.Time("estimated_market_value_date").
			Optional(),
		field.String("estimated_market_value_justification").
			MaxLen(1000).
			Optional(),

		// ------------------------------------
		// Sold Details
		field.Time("sold_date").
			Optional(),
		field.String("sold_to").
			Optional(),
		field.Float("sold_price").
			Default(0),
		field.Bool("garage_sale_price_known").Default(false),
		field.String("garage_disposition_kind").MaxLen(7).Default(""),
		field.String("garage_disposition_precision").MaxLen(7).Default(""),
		field.String("garage_disposition_date").MaxLen(10).Default(""),
		field.Text("garage_disposition_notes").MaxLen(1000).Default(""),
		field.String("sold_notes").
			MaxLen(1000).
			Optional(),
	}
}

// Edges of the Entity.
func (Entity) Edges() []ent.Edge {
	owned := func(s string, t any) ent.Edge {
		return edge.To(s, t).
			Annotations(entsql.Annotation{
				OnDelete: entsql.Cascade,
			})
	}

	return []ent.Edge{
		edge.To("children", Entity.Type).
			From("parent").
			Unique(),
		// Location override, only set when "parent" is a non-location entity.
		// Otherwise NULL and the location comes from walking the parent chain.
		// See repo.resolveLocationOverride (#1688).
		edge.To("location_entities", Entity.Type).
			From("location").
			Unique(),
		edge.From("tag", Tag.Type).
			Ref("entities"),
		edge.From("entity_type", EntityType.Type).
			Ref("entities").
			Unique().
			Required(),
		edge.To("cable_profile", CableProfile.Type).Unique().StructTag(`json:"-"`).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("vehicle_profile", VehicleProfile.Type).Unique().StructTag(`json:"-"`).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("garage_coverage_terms", GarageCoverageTerm.Type).Ref("entity").StructTag(`json:"-"`),
		edge.From("garage_renewal_terms", GarageRenewalTerm.Type).Ref("entity").StructTag(`json:"-"`),
		owned("fields", EntityField.Type),
		owned("maintenance_entries", MaintenanceEntry.Type),
		owned("attachments", Attachment.Type),
	}
}
