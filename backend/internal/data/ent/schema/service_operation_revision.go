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

type ServiceOperationRevision struct{ ent.Schema }

func (ServiceOperationRevision) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceOperationRevision) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("key").MaxLen(100),
		field.Int("revision"),
		field.String("definition"),
		field.Bool("retired").Default(false),
	}
}

func (ServiceOperationRevision) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (ServiceOperationRevision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "key", "revision").Unique(),
	}
}
