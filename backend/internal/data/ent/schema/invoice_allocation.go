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

type InvoiceAllocation struct{ ent.Schema }

func (InvoiceAllocation) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (InvoiceAllocation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("invoice_id", uuid.UUID{}).Immutable(),
		field.UUID("visit_id", uuid.UUID{}).Unique().Immutable(),
		field.Int64("amount_minor"),
	}
}

func (InvoiceAllocation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("invoice", ServiceInvoice.Type).Field("invoice_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (InvoiceAllocation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("invoice_id", "id"),
	}
}
