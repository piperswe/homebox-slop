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

type UsageMeter struct{ ent.Schema }

func (UsageMeter) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (UsageMeter) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("name").NotEmpty().MaxLen(100),
		field.Enum("dimension").Values("distance", "duration", "cycles", "volume").Immutable(),
		field.Enum("mode").Values("counter", "trips").Immutable(),
		field.String("display_unit").NotEmpty().MaxLen(16),
		field.Bool("is_primary").Default(false),
		field.Bool("prior_known").Default(false),
		field.String("annual_override").MaxLen(80).Optional().Nillable(),
		field.Int("revision").Default(1).Positive(),
	}
}

func (UsageMeter) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("segments", MeterSegment.Type).Ref("meter"),
		edge.From("readings", UsageReading.Type).Ref("meter"),
	}
}

func (UsageMeter) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "id"),
		index.Fields("entity_id").Unique().Annotations(entsql.IndexWhere("is_primary")),
	}
}
