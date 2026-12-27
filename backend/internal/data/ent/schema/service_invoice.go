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

type ServiceInvoice struct{ ent.Schema }

func (ServiceInvoice) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceInvoice) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("provider_id", uuid.UUID{}).Optional().Nillable(),
		field.String("provider_name").MaxLen(200).Default(""),
		field.String("number").MaxLen(200).Default(""),
		field.String("price_currency").MaxLen(10).Optional().Nillable(),
		field.Int("currency_exponent").Default(0),
		field.Int64("total_minor").Optional().Nillable(),
		field.String("transaction_currency").MaxLen(10).Optional().Nillable(),
		field.Int("revision").Default(1),
	}
}

func (ServiceInvoice) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("provider", GarageProvider.Type).Field("provider_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}

func (ServiceInvoice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "id"),
	}
}
