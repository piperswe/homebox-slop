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

type GarageRestorationProject struct{ ent.Schema }
type GarageRestorationTask struct{ ent.Schema }

func (GarageRestorationProject) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageRestorationTask) Mixin() []ent.Mixin    { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageRestorationProject) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("name").NotEmpty().MaxLen(200),
		field.String("status").MaxLen(16),
		field.String("private_notes").MaxLen(4000).Default(""),
		field.Int64("budget_minor").NonNegative().Optional().Nillable(),
		field.String("budget_currency").MaxLen(10).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}
func (GarageRestorationProject) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
func (GarageRestorationProject) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "id")}
}

func (GarageRestorationTask) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("project_id", uuid.UUID{}).Immutable(),
		field.UUID("issue_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("part_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("location_id", uuid.UUID{}).Optional().Nillable(),
		field.String("name").NotEmpty().MaxLen(200),
		field.Int("position").NonNegative(),
		field.String("phase").MaxLen(20),
		field.String("status").MaxLen(16),
		field.Int("progress").Min(0).Max(100),
		field.String("storage_label").MaxLen(200).Default(""),
		field.String("part_wanted").MaxLen(200).Default(""),
		field.String("sourcing").MaxLen(600).Default(""),
		field.String("reversal").MaxLen(4000).Default(""),
		field.String("private_notes").MaxLen(4000).Default(""),
		field.Int64("estimate_minor").NonNegative().Optional().Nillable(),
		field.Int64("commitment_minor").NonNegative().Optional().Nillable(),
		field.String("planning_currency").MaxLen(10).Default(""),
		field.Int("revision").Positive().Default(1),
	}
}
func (GarageRestorationTask) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("project", GarageRestorationProject.Type).Field("project_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("issue", GarageIssue.Type).Field("issue_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("part", Entity.Type).Field("part_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("location", Entity.Type).Field("location_id").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
func (GarageRestorationTask) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("project_id", "position", "id"), index.Fields("issue_id"), index.Fields("visit_id"),
		index.Fields("part_id"), index.Fields("location_id"),
	}
}
