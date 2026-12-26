package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type ServiceVisit struct{ ent.Schema }

func (ServiceVisit) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceVisit) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("entry_id", uuid.UUID{}).Unique().Immutable(),
		field.UUID("provider_id", uuid.UUID{}).Optional().Nillable(),
		field.String("provider_name").MaxLen(200).Default(""),
		field.UUID("reading_id", uuid.UUID{}).Optional().Nillable(),
		field.String("invoice_number").MaxLen(200).Default(""),
		field.String("payer").MaxLen(25),
		field.String("cost_kind").MaxLen(20),
		field.String("price_currency").MaxLen(10).Optional().Nillable(),
		field.Int("currency_exponent").Default(0),
		field.Int64("total_minor").Optional().Nillable(),
		field.String("transaction_currency").MaxLen(10).Optional().Nillable(),
		field.Int64("converted_minor").Optional().Nillable(),
		field.Int("converted_exponent").Default(0),
		field.String("conversion_source").MaxLen(255).Default(""),
		field.Int("revision").Default(1),
	}
}

func (ServiceVisit) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entry", MaintenanceEntry.Type).Field("entry_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("provider", GarageProvider.Type).Field("provider_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("reading", UsageReading.Type).Field("reading_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (ServiceVisit) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "id"),
		index.Fields("group_id", "provider_id"),
		index.Fields("reading_id"),
	}
}
