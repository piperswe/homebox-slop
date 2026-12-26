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

// ScheduleContext supplies a stable identity for a track occurrence, ride
// checklist or storage period, independent of its editable calendar dates.
type ScheduleContext struct{ ent.Schema }

func (ScheduleContext) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleContext) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("series_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("kind").MaxLen(12).Immutable(),
		field.String("name").MaxLen(200),
		field.String("date").MaxLen(10),
		field.String("finish_date").MaxLen(10).Default(""),
		field.String("time_zone").MaxLen(100),
		field.Int("occurrence").Positive().Default(1).Immutable(),
		field.Int("repeat_months").NonNegative().Default(0),
		field.Int("repeat_days").NonNegative().Default(0),
		field.String("series_date").MaxLen(10).Default(""),
		field.Bool("cancelled").Default(false),
		field.Int("session_count").NonNegative().Default(0),
		field.Int("sessions_opened").NonNegative().Default(0),
		field.Int("sessions_closed").NonNegative().Default(0),
		field.String("distance").MaxLen(20).Default(""),
		field.String("distance_unit").MaxLen(10).Default(""),
		field.String("duration").MaxLen(20).Default(""),
		field.String("duration_unit").MaxLen(10).Default(""),
		field.Int("revision").Default(1),
	}
}

func (ScheduleContext) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("occurrences", ScheduleContext.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}).
			From("series").Field("series_id").Unique().Immutable(),
	}
}

func (ScheduleContext) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "kind", "date", "id"), index.Fields("series_id", "occurrence").Unique(),
	}
}

type ScheduleConditionReport struct{ ent.Schema }

func (ScheduleConditionReport) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleConditionReport) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("role_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable(),
		field.String("signal").MaxLen(120),
		field.String("date").MaxLen(10),
		field.Int("day_order").NonNegative().Default(0),
		field.String("value").MaxLen(20).Default(""),
		field.String("unit").MaxLen(30).Default(""),
		field.String("method").MaxLen(250).Default(""),
		field.String("source").MaxLen(250).Default(""),
		field.Bool("indicated_due").Default(false),
		field.Bool("after_service").Default(false),
		field.Bool("verified").Default(false),
		field.Int("revision").Default(1),
	}
}

func (ScheduleConditionReport) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (ScheduleConditionReport) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "signal", "date", "id")}
}
