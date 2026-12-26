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

// GarageServiceComponent records the physical target of a service operation.
// Several operations may target the same part without copying the service visit.
type GarageServiceComponent struct{ ent.Schema }

func (GarageServiceComponent) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageServiceComponent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("line_id", uuid.UUID{}).Unique().Immutable(),
		field.UUID("part_id", uuid.UUID{}).Immutable(),
		field.UUID("installation_id", uuid.UUID{}).Optional().Nillable().Immutable(),
	}
}

func (GarageServiceComponent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("line", ServiceLine.Type).Field("line_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("part", Entity.Type).Field("part_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("installation", GarageInstallation.Type).Field("installation_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (GarageServiceComponent) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "part_id", "line_id"), index.Fields("installation_id", "line_id")}
}
