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

type ServiceAppointment struct{ ent.Schema }

func (ServiceAppointment) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceAppointment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("entry_id", uuid.UUID{}).Unique().Immutable(),
		field.Enum("state").Values("pending", "completed", "cancelled").Default("pending"),
		field.Int("revision").Positive().Default(1),
	}
}

func (ServiceAppointment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entry", MaintenanceEntry.Type).Field("entry_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("targets", ServiceAppointmentTarget.Type),
	}
}

func (ServiceAppointment) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entry_id").Unique(), index.Fields("entity_id", "state", "id")}
}

type ServiceAppointmentTarget struct{ ent.Schema }

func (ServiceAppointmentTarget) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceAppointmentTarget) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("appointment_id", uuid.UUID{}).Immutable(),
		field.UUID("schedule_revision_id", uuid.UUID{}).Immutable(),
		field.UUID("baseline_line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("context_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("condition_report_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("wheel_measurement_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Enum("baseline_kind").Values("none", "starting", "line").Default("none").Immutable(),
		field.Int("slot").Positive().Immutable(),
		field.String("phase").MaxLen(24).Default("").Immutable(),
		field.Int("session").NonNegative().Default(0).Immutable(),
		field.Int("target_order").NonNegative().Immutable(),
		field.Enum("outcome").Values("pending", "performed", "deferred", "cancelled").Default("pending"),
		field.UUID("performed_line_id", uuid.UUID{}).Optional().Nillable(),
	}
}

func (ServiceAppointmentTarget) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("appointment", ServiceAppointment.Type).Ref("targets").Field("appointment_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Required().Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("baseline_line", ServiceLine.Type).Field("baseline_line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("context", ScheduleContext.Type).Field("context_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("condition_report", ScheduleConditionReport.Type).Field("condition_report_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("wheel_measurement", GarageWheelMeasurement.Type).Field("wheel_measurement_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("performed_line", ServiceLine.Type).Field("performed_line_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (ServiceAppointmentTarget) Indexes() []ent.Index {
	return []ent.Index{index.Fields("wheel_measurement_id"),
		index.Fields("appointment_id", "target_order").Unique(),
		index.Fields("schedule_revision_id", "outcome"),
		index.Fields("performed_line_id"),
	}
}

func (ServiceAppointmentTarget) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"wheel_condition_source": "wheel_measurement_id IS NULL OR (phase = 'condition' AND condition_report_id IS NULL AND context_id IS NULL)",
	})}
}
