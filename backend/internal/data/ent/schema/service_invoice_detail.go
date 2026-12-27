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

type ServiceInvoiceDetail struct{ ent.Schema }

func (ServiceInvoiceDetail) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceInvoiceDetail) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("invoice_id", uuid.UUID{}).Immutable(),
		field.Int("line_order"),
		field.String("definition"),
		field.String("answers"),
		field.String("notes").MaxLen(1500).Default(""),
	}
}

func (ServiceInvoiceDetail) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("invoice", ServiceInvoice.Type).Field("invoice_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (ServiceInvoiceDetail) Indexes() []ent.Index {
	return []ent.Index{index.Fields("invoice_id", "line_order").Unique()}
}
