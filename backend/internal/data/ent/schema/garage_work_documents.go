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

type GarageWorkDocument struct{ ent.Schema }

func (GarageWorkDocument) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageWorkDocument) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("issue_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("project_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("document_id", uuid.UUID{}).Immutable(),
	}
}

func (GarageWorkDocument) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("issue", GarageIssue.Type).Field("issue_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("project", GarageRestorationProject.Type).Field("project_id").Unique().Immutable().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("document", GarageDocument.Type).Field("document_id").Unique().Required().Immutable().
			Annotations(entsql.OnDelete(entsql.Restrict)),
	}
}

func (GarageWorkDocument) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("issue_id", "document_id").Unique(),
		index.Fields("project_id", "document_id").Unique(),
		index.Fields("document_id"),
	}
}

func (GarageWorkDocument) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Checks(map[string]string{"garage_work_document_owner": "(CASE WHEN issue_id IS NOT NULL THEN 1 ELSE 0 END) + (CASE WHEN project_id IS NOT NULL THEN 1 ELSE 0 END) = 1"}),
	}
}
