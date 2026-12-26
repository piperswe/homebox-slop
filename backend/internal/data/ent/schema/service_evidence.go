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

type ServiceEvidence struct{ ent.Schema }

func (ServiceEvidence) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (ServiceEvidence) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("visit_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("historical_event_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("invoice_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
		field.String("kind").MaxLen(25),
	}
}

func (ServiceEvidence) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("visit", ServiceVisit.Type).Field("visit_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("historical_event", HistoricalEvent.Type).Field("historical_event_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("invoice", ServiceInvoice.Type).Field("invoice_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Restrict}),
	}
}

func (ServiceEvidence) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("visit_id", "attachment_id").Unique(),
		index.Fields("historical_event_id", "attachment_id").Unique(),
		index.Fields("invoice_id", "attachment_id").Unique(),
		index.Fields("attachment_id"),
	}
}
