package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type ScheduleDecision struct{ ent.Schema }

func (ScheduleDecision) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleDecision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("schedule_revision_id", uuid.UUID{}).Immutable(),
		field.UUID("baseline_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("context_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("condition_report_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("wheel_measurement_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("until_meter_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Bool("starting_baseline").Default(false).Immutable(),
		field.Int("slot").Positive().Immutable(),
		field.String("phase").MaxLen(24).Default("").Immutable(),
		field.Int("session").NonNegative().Default(0).Immutable(),
		field.String("kind").MaxLen(12).Immutable(),
		field.String("reason").MaxLen(800).Default("").Immutable(),
		field.String("until_date").MaxLen(10).Default("").Immutable(),
		field.String("until_quantity").MaxLen(128).Default("").Immutable(),
		field.Int("until_continuity").NonNegative().Default(0).Immutable(),
	}
}

func (ScheduleDecision) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("baseline_line", ServiceLine.Type).Field("baseline_line_id").Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("context", ScheduleContext.Type).Field("context_id").Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("condition_report", ScheduleConditionReport.Type).Field("condition_report_id").Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("wheel_measurement", GarageWheelMeasurement.Type).Field("wheel_measurement_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("until_meter", UsageMeter.Type).Field("until_meter_id").Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (ScheduleDecision) Indexes() []ent.Index {
	return []ent.Index{index.Fields("wheel_measurement_id"), index.Fields("schedule_revision_id", "created_at", "id")}
}

type ScheduleCompletion struct{ ent.Schema }

func (ScheduleCompletion) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleCompletion) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("schedule_revision_id", uuid.UUID{}).Immutable(),
		field.UUID("context_id", uuid.UUID{}).Immutable(),
		field.UUID("line_id", uuid.UUID{}),
		field.Int("session").NonNegative().Default(0).Immutable(),
		field.String("window_from").MaxLen(10).Default(""),
		field.String("window_through").MaxLen(10).Default(""),
	}
}

func (ScheduleCompletion) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("context", ScheduleContext.Type).Field("context_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("line", ServiceLine.Type).Field("line_id").Required().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (ScheduleCompletion) Indexes() []ent.Index {
	return []ent.Index{index.Fields("schedule_revision_id", "context_id", "session").Unique()}
}

func (ScheduleDecision) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"wheel_condition_source": "wheel_measurement_id IS NULL OR (phase = 'condition' AND condition_report_id IS NULL AND context_id IS NULL)",
	})}
}
