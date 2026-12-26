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

type EquipmentRole struct{ ent.Schema }

func (EquipmentRole) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (EquipmentRole) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("component").MaxLen(80),
		field.String("position").MaxLen(80).Default(""),
		field.String("name").MaxLen(200),
		field.Bool("retired").Default(false),
		field.Int("revision").Default(1),
	}
}

func (EquipmentRole) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (EquipmentRole) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "component", "position", "name").Unique(),
	}
}
