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

// GarageCorrection records an attributable correction to an item's history.
type GarageCorrection struct{ ent.Schema }

func (GarageCorrection) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageCorrection) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("actor_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("actor_label").NotEmpty().MaxLen(255).Immutable(),
		field.Bool("historical").Default(false).Immutable(),
		field.String("reason").NotEmpty().MaxLen(2000).Immutable(),
		field.String("old_value").MaxLen(16384).Immutable(),
		field.String("new_value").MaxLen(16384).Immutable(),
	}
}

func (GarageCorrection) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("actor", User.Type).Field("actor_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (GarageCorrection) Indexes() []ent.Index {
	return []ent.Index{index.Fields("entity_id", "created_at")}
}
