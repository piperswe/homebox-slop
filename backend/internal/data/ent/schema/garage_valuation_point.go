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

type GarageValuationPoint struct{ ent.Schema }

func (GarageValuationPoint) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageValuationPoint) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("date").MaxLen(10),
		field.Int64("amount_minor"),
		field.String("currency").MaxLen(10),
		field.Int("currency_exponent"),
		field.String("source").MaxLen(255),
		field.Int("revision").Default(1),
	}
}

func (GarageValuationPoint) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageValuationPoint) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "entity_id", "date", "id"),
	}
}
