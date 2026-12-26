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

type UsageCorrectionLink struct{ ent.Schema }

func (UsageCorrectionLink) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (UsageCorrectionLink) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("reading_id", uuid.UUID{}).Immutable(),
		field.UUID("correction_id", uuid.UUID{}).Unique().Immutable(),
	}
}

func (UsageCorrectionLink) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("reading", UsageReading.Type).Field("reading_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("correction", GarageCorrection.Type).Field("correction_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (UsageCorrectionLink) Indexes() []ent.Index {
	return []ent.Index{index.Fields("reading_id", "created_at", "id")}
}
