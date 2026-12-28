package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type GarageInspectionChecklist struct{ ent.Schema }
type GarageInspection struct{ ent.Schema }
type GarageIssueEvidence struct{ ent.Schema }

func (GarageInspectionChecklist) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageInspection) Mixin() []ent.Mixin          { return []ent.Mixin{mixins.BaseMixin{}} }
func (GarageIssueEvidence) Mixin() []ent.Mixin       { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageInspectionChecklist) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_inspection_checklists_revision_check": "revision > 0",
	})}
}

func (GarageInspectionChecklist) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("name").NotEmpty().MaxLen(200),
		field.JSON("checks", []garage.InspectionCheck{}),
		field.Int("revision").Positive().Default(1),
	}
}
func (GarageInspectionChecklist) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
func (GarageInspectionChecklist) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "id")}
}

func (GarageInspection) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("checklist_id", uuid.UUID{}).Immutable(),
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Int("checklist_revision").Positive().Immutable(),
		field.String("name").NotEmpty().MaxLen(200).Immutable(),
		field.String("date").MaxLen(10).Immutable(),
		field.String("private_notes").MaxLen(4000).Default("").Immutable(),
		field.JSON("results", []garage.InspectionResult{}).Immutable(),
	}
}
func (GarageInspection) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("checklist", GarageInspectionChecklist.Type).Field("checklist_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Restrict)),
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
func (GarageInspection) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "date", "created_at", "id"), index.Fields("checklist_id"), index.Fields("visit_id")}
}

func (GarageIssueEvidence) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"garage_issue_evidences_kind_check":  "kind IN ('evidence', 'before', 'after')",
		"garage_issue_evidences_owner_check": "(CASE WHEN observation_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN inspection_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN task_id IS NULL THEN 0 ELSE 1 END) = 1",
	})}
}

func (GarageIssueEvidence) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("observation_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("inspection_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("task_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
		field.String("kind").MaxLen(12).Immutable(),
	}
}
func (GarageIssueEvidence) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("observation", GarageObservation.Type).Field("observation_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("inspection", GarageInspection.Type).Field("inspection_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("task", GarageRestorationTask.Type).Field("task_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}
func (GarageIssueEvidence) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("attachment_id"),
		index.Fields("observation_id", "attachment_id", "kind").Unique(),
		index.Fields("inspection_id", "attachment_id", "kind").Unique(),
		index.Fields("task_id", "attachment_id", "kind").Unique(),
	}
}
