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

type GarageProvider struct{ ent.Schema }

func (GarageProvider) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageProvider) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("name").MaxLen(200),
		field.String("contact").MaxLen(500).Default(""),
		field.String("location").MaxLen(500).Default(""),
		field.String("notes").MaxLen(2500).Default(""),
		field.Bool("diy").Default(false),
		field.Bool("retired").Default(false),
		field.Int("revision").Default(1),
	}
}

func (GarageProvider) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (GarageProvider) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "name", "id"),
	}
}
