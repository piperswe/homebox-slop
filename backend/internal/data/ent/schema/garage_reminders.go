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

// GarageDeadline is the local identity of a current or historical reminder
// occurrence. Each occurrence belongs to exactly one authoritative source.
type GarageDeadline struct{ ent.Schema }

func (GarageDeadline) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageDeadline) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("appointment_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("issue_followup_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("schedule_revision_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("renewal_term_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("coverage_term_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("baseline_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("context_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("condition_report_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("wheel_measurement_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Bool("starting_baseline").Default(false).Immutable(),
		field.Int("slot").NonNegative().Default(0).Immutable(),
		field.String("phase").MaxLen(24).Default("").Immutable(),
		field.Int("session").NonNegative().Default(0).Immutable(),
		// A deterministic lookup key derived from the typed source fields.
		field.String("occurrence_key").MaxLen(160).Immutable(),
		field.String("quiet_through_stage").MaxLen(16).Default(""),
	}
}

func (GarageDeadline) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("appointment", ServiceAppointment.Type).Field("appointment_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("issue_followup", GarageIssueFollowup.Type).Field("issue_followup_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("renewal_term", GarageRenewalTerm.Type).Field("renewal_term_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("coverage_term", GarageCoverageTerm.Type).Field("coverage_term_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("baseline_line", ServiceLine.Type).Field("baseline_line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("context", ScheduleContext.Type).Field("context_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("condition_report", ScheduleConditionReport.Type).Field("condition_report_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("wheel_measurement", GarageWheelMeasurement.Type).Field("wheel_measurement_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageDeadline) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "occurrence_key").Unique(),
		index.Fields("wheel_measurement_id"), index.Fields("renewal_term_id"), index.Fields("coverage_term_id"), index.Fields("issue_followup_id"),
	}
}

func (GarageDeadline) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_deadline_wheel_condition": "wheel_measurement_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition' AND condition_report_id IS NULL AND context_id IS NULL)",
		"garage_deadline_source": "(CASE WHEN appointment_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN schedule_revision_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN renewal_term_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN coverage_term_id IS NULL THEN 0 ELSE 1 END) + " +
			"(CASE WHEN issue_followup_id IS NULL THEN 0 ELSE 1 END) = 1",
	})}
}

type GarageDelivery struct{ ent.Schema }

func (GarageDelivery) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageDelivery) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("deadline_id", uuid.UUID{}).Immutable(),
		field.UUID("destination_id", uuid.UUID{}).Immutable(),
		field.Enum("stage").Values("approaching", "due", "check_reading").Immutable(),
		field.Enum("state").Values("sending", "delivered", "retry", "dormant", "uncertain"),
		field.UUID("claim_token", uuid.UUID{}).Optional().Nillable(),
		field.Int("attempts").Positive(),
		field.Time("next_at").Optional().Nillable(),
	}
}

func (GarageDelivery) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("deadline", GarageDeadline.Type).Field("deadline_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("destination", Notifier.Type).Field("destination_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageDelivery) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("deadline_id", "destination_id", "stage").Unique(),
		index.Fields("state", "next_at"),
		index.Fields("destination_id", "claim_token"),
	}
}

type GarageReminderRun struct{ ent.Schema }

func (GarageReminderRun) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageReminderRun) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Unique().Immutable(),
		field.Time("last_evaluated_at").Optional().Nillable(),
		field.Time("next_calendar_at").Optional().Nillable(),
		field.Time("last_failure_at").Optional().Nillable(),
		field.Bool("restore_review").Default(false),
		field.Int64("desired_generation").NonNegative().Default(0),
		field.Int64("evaluated_generation").NonNegative().Default(0),
	}
}

func (GarageReminderRun) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageReminderRun) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id").Unique()}
}
