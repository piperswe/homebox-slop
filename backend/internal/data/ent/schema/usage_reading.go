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

type UsageReading struct{ ent.Schema }

func (UsageReading) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (UsageReading) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("meter_id", uuid.UUID{}).Immutable(),
		field.UUID("segment_id", uuid.UUID{}).Immutable(),
		field.Bool("opens_segment").Default(false).Immutable(),
		field.String("observed_date").NotEmpty().MaxLen(10),
		field.String("observed_time").MaxLen(5).Default(""),
		field.Int("day_order").Positive(),
		field.String("trip_start_date").MaxLen(10).Default(""),
		field.String("trip_start_time").MaxLen(5).Default(""),
		field.Int("trip_start_order").NonNegative().Default(0),
		field.String("raw_value").NotEmpty().MaxLen(20),
		field.String("raw_unit").NotEmpty().MaxLen(16),
		field.String("normalized_value").NotEmpty().MaxLen(80),
		field.String("source").NotEmpty().MaxLen(100).Immutable(),
		field.String("source_key").MaxLen(255).Optional().Nillable().Immutable(),
		field.Int("revision").Default(1).Positive(),
	}
}

func (UsageReading) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("segment", MeterSegment.Type).Field("segment_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("correction_links", UsageCorrectionLink.Type).Ref("reading"),
	}
}

func (UsageReading) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("meter_id", "observed_date", "day_order").Unique(),
		index.Fields("meter_id", "source", "source_key").Unique(),
		index.Fields("segment_id"),
		index.Fields("segment_id").StorageKey("usagereading_segment_opening").Unique().Annotations(entsql.IndexWhere("opens_segment")),
	}
}
