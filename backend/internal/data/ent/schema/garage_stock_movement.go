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

type GarageStockMovement struct{ ent.Schema }

func (GarageStockMovement) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (GarageStockMovement) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("item_id", uuid.UUID{}).Immutable(),
		field.UUID("line_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("source_line_id", uuid.UUID{}).Immutable(),
		field.UUID("reversal_of_id", uuid.UUID{}).Optional().Nillable().Unique().Immutable(),
		field.UUID("purchase_item_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Int64("delta").Immutable(),
	}
}

func (GarageStockMovement) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("item", Entity.Type).Field("item_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("line", ServiceLine.Type).Field("line_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("purchase_item", Entity.Type).Field("purchase_item_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
		edge.To("reversed_by", GarageStockMovement.Type).Unique().
			From("reversal_of").Field("reversal_of_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.NoAction}),
	}
}

func (GarageStockMovement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "source_line_id", "item_id"),
		index.Fields("group_id", "item_id", "id"),
	}
}
