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

type ServicePackage struct{ ent.Schema }

func (ServicePackage) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServicePackage) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("name").MaxLen(200),
		field.String("definition"),
		field.Int("revision").Default(1),
		field.Bool("retired").Default(false),
	}
}

func (ServicePackage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (ServicePackage) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "id")}
}
