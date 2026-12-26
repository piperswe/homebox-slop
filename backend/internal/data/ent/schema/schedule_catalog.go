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

type CatalogComponentObservation struct{ ent.Schema }

func (CatalogComponentObservation) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (CatalogComponentObservation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("role_id", uuid.UUID{}).Immutable(),
		field.UUID("accounted_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Int("revision").Positive().Immutable(),
		field.String("observed_on").MaxLen(10).Immutable(),
		field.String("make").MaxLen(100).Immutable(),
		field.String("model").MaxLen(160).Immutable(),
		field.String("confidence").MaxLen(16).Immutable(),
		field.String("evidence").MaxLen(500).Default("").Immutable(),
	}
}

func (CatalogComponentObservation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("role", EquipmentRole.Type).Field("role_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("accounted_line", ServiceLine.Type).Field("accounted_line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.From("accounted_lines", CatalogObservationLine.Type).Ref("observation"),
	}
}

func (CatalogComponentObservation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("role_id", "revision").Unique(), index.Fields("accounted_line_id")}
}

type ScheduleCatalogSource struct{ ent.Schema }

func (ScheduleCatalogSource) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleCatalogSource) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("schedule_revision_id", uuid.UUID{}).Unique().Immutable(),
		field.UUID("observation_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("snapshot").MaxLen(32768).Immutable(),
		field.String("digest").MaxLen(64).Immutable(),
	}
}

func (ScheduleCatalogSource) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("observation", CatalogComponentObservation.Type).Field("observation_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (ScheduleCatalogSource) Indexes() []ent.Index {
	return []ent.Index{index.Fields("observation_id")}
}

type CatalogObservationLine struct{ ent.Schema }

func (CatalogObservationLine) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (CatalogObservationLine) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("observation_id", uuid.UUID{}).Immutable(),
		field.UUID("line_id", uuid.UUID{}).Immutable(),
	}
}

func (CatalogObservationLine) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("observation", CatalogComponentObservation.Type).Field("observation_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("line", ServiceLine.Type).Field("line_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CatalogObservationLine) Indexes() []ent.Index {
	return []ent.Index{index.Fields("observation_id", "line_id").Unique(), index.Fields("line_id")}
}
