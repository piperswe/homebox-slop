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

type HistoricalEvent struct{ ent.Schema }

func (HistoricalEvent) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (HistoricalEvent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("reconciled_visit_id", uuid.UUID{}).Optional().Nillable().Unique(),
		field.String("title").MaxLen(255),
		field.String("notes").MaxLen(2500).Default(""),
		field.String("precision").MaxLen(10),
		field.String("date_from").MaxLen(10).Default(""),
		field.String("date_to").MaxLen(10).Default(""),
		field.String("payer").MaxLen(25),
		field.String("cost_kind").MaxLen(20),
		field.String("price_currency").MaxLen(10).Optional().Nillable(),
		field.Int("currency_exponent").Default(0),
		field.Int64("total_minor").Optional().Nillable(),
		field.String("confidence").MaxLen(25),
		field.String("provenance").MaxLen(25),
		field.String("reported_reading").MaxLen(20).Default(""),
		field.String("reading_unit").MaxLen(16).Default(""),
		field.UUID("provider_id", uuid.UUID{}).Optional().Nillable(),
		field.String("provider_name").MaxLen(200).Default(""),
		field.Int("revision").Default(1),
	}
}

func (HistoricalEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("reconciled_visit", ServiceVisit.Type).Field("reconciled_visit_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("provider", GarageProvider.Type).Field("provider_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (HistoricalEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "date_from", "id"),
		index.Fields("group_id", "id"),
	}
}
