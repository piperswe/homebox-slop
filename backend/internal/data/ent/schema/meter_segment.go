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

type MeterSegment struct{ ent.Schema }

func (MeterSegment) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (MeterSegment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("meter_id", uuid.UUID{}).Immutable(),
		field.Enum("kind").Values("initial", "replacement", "rollover"),
		field.String("unit").MaxLen(16).Default(""),
		field.String("capacity").MaxLen(20).Default(""),
		field.String("prior_final").MaxLen(20).Default(""),
		field.String("new_start").MaxLen(20).Default(""),
	}
}

func (MeterSegment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (MeterSegment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("meter_id", "kind"),
		index.Fields("meter_id").Unique().Annotations(entsql.IndexWhere("kind = 'initial'")),
	}
}
