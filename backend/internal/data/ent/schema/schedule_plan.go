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

type SchedulePlan struct{ ent.Schema }

func (SchedulePlan) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (SchedulePlan) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("name").MaxLen(200),
		field.String("basis").MaxLen(20),
		field.Bool("enabled").Default(false),
		field.Bool("severe_duty").Default(false),
		field.String("active_from").MaxLen(10).Default(""),
		field.String("active_through").MaxLen(10).Default(""),
		field.Int("revision").Default(1),
	}
}

func (SchedulePlan) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("rules", ScheduleRule.Type).Ref("plan"),
	}
}

func (SchedulePlan) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "id")}
}

type ScheduleRule struct{ ent.Schema }

func (ScheduleRule) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleRule) Fields() []ent.Field {
	return []ent.Field{field.UUID("plan_id", uuid.UUID{}).Immutable(), field.Bool("retired").Default(false)}
}

func (ScheduleRule) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("plan", SchedulePlan.Type).Field("plan_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.From("revisions", ScheduleRuleRevision.Type).Ref("rule"),
	}
}

func (ScheduleRule) Indexes() []ent.Index {
	return []ent.Index{index.Fields("plan_id", "id")}
}

type ScheduleRuleRevision struct{ ent.Schema }

func (ScheduleRuleRevision) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleRuleRevision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("rule_id", uuid.UUID{}).Immutable(),
		field.UUID("role_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("operation_revision_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Int("revision").Positive().Immutable(),
		field.String("name").MaxLen(200).Immutable(),
		field.String("operation_key").MaxLen(100).Immutable(),
		field.Int("operation_revision").Positive().Immutable(),
		field.String("effect").MaxLen(60).Immutable(),
		field.String("mode").MaxLen(24).Immutable(),
		field.Bool("confirmed").Default(false).Immutable(),
		field.String("source_name").MaxLen(255).Default("").Immutable(),
		field.String("source_reference").MaxLen(500).Default("").Immutable(),
		field.String("effective_from").MaxLen(10).Default("").Immutable(),
		field.String("eligible_from").MaxLen(10).Default("").Immutable(),
		field.String("baseline_from").MaxLen(10).Default("").Immutable(),
		field.String("baseline_through").MaxLen(10).Default("").Immutable(),
		field.Int("baseline_order").NonNegative().Default(0).Immutable(),
		field.String("baseline_phase").MaxLen(12).Default("").Immutable(),
		field.Int("fixed_first_slot").NonNegative().Default(0).Immutable(),
		field.Int("fixed_early_days").NonNegative().Default(0).Immutable(),
		field.String("fixed_early_usage").MaxLen(20).Default("").Immutable(),
		field.String("condition_signal").MaxLen(120).Default("").Immutable(),
		field.String("condition_comparison").MaxLen(25).Default("").Immutable(),
		field.String("condition_threshold").MaxLen(20).Default("").Immutable(),
		field.String("condition_unit").MaxLen(30).Default("").Immutable(),
		field.Int("task_days").NonNegative().Default(0).Immutable(),
		field.Bool("riding_only").Default(false).Immutable(),
	}
}

func (ScheduleRuleRevision) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("rule", ScheduleRule.Type).Field("rule_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("role", EquipmentRole.Type).Field("role_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("operation", ServiceOperationRevision.Type).Field("operation_revision_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.From("limits", ScheduleRuleLimit.Type).Ref("schedule_revision"),
		edge.From("catalog_sources", ScheduleCatalogSource.Type).Ref("schedule_revision"),
	}
}

func (ScheduleRuleRevision) Indexes() []ent.Index {
	return []ent.Index{index.Fields("rule_id", "revision").Unique()}
}

type ScheduleRuleLimit struct{ ent.Schema }

func (ScheduleRuleLimit) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ScheduleRuleLimit) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("schedule_revision_id", uuid.UUID{}).Immutable(),
		field.UUID("meter_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("baseline_reading_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("variant").MaxLen(20).Immutable(),
		field.Int("months").NonNegative().Default(0).Immutable(),
		field.Int("days").NonNegative().Default(0).Immutable(),
		field.Int("lead_days").NonNegative().Default(0).Immutable(),
		field.String("amount").MaxLen(20).Default("").Immutable(),
		field.String("unit").MaxLen(10).Default("").Immutable(),
		field.String("lead_usage").MaxLen(20).Default("").Immutable(),
		field.String("baseline_lifetime").MaxLen(128).Default("").Immutable(),
		field.Int("source_months").NonNegative().Default(0).Immutable(),
		field.Int("source_days").NonNegative().Default(0).Immutable(),
		field.String("source_amount").MaxLen(20).Default("").Immutable(),
		field.String("source_unit").MaxLen(10).Default("").Immutable(),
	}
}

func (ScheduleRuleLimit) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("schedule_revision", ScheduleRuleRevision.Type).Field("schedule_revision_id").Required().Immutable().Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("meter", UsageMeter.Type).Field("meter_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("baseline_reading", UsageReading.Type).Field("baseline_reading_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (ScheduleRuleLimit) Indexes() []ent.Index {
	return []ent.Index{index.Fields("schedule_revision_id", "variant").Unique()}
}
