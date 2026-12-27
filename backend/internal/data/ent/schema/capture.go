package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

type CaptureDraft struct{ ent.Schema }

func (CaptureDraft) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (CaptureDraft) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
		field.UUID("document_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("digest").MaxLen(64).Immutable(),
		field.String("model").MaxLen(100).Default("").Immutable(),
		field.String("provider").MaxLen(50).Default("").Immutable(),
		field.String("task").MaxLen(20).Immutable(),
		field.String("payload").Immutable(),
		field.Time("expires_at").Immutable(),
	}
}

func (CaptureDraft) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("document", GarageDocument.Type).Field("document_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CaptureDraft) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "entity_id", "expires_at"),
		index.Fields("expires_at"),
		index.Fields("document_id"),
	}
}

// CaptureSource is durable provenance for explicitly accepted facts. It has
// no dependency on the expiring draft or the extraction service settings.
type CaptureSource struct{ ent.Schema }

func (CaptureSource) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (CaptureSource) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.UUID("attachment_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("document_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("usage_reading_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("service_visit_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("historical_event_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Bool("item_disposition").Default(false).Immutable(),
		field.String("digest").MaxLen(64).Immutable(),
		field.String("source_key").MaxLen(64).Immutable(),
		field.String("task").MaxLen(20).Immutable(),
		field.String("provider").MaxLen(50).Default("").Immutable(),
		field.String("model").MaxLen(100).Default("").Immutable(),
		field.String("source_location").MaxLen(40).Immutable(),
	}
}

func (CaptureSource) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("document", GarageDocument.Type).Field("document_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
		edge.To("usage_reading", UsageReading.Type).Field("usage_reading_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("service_visit", ServiceVisit.Type).Field("service_visit_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("historical_event", HistoricalEvent.Type).Field("historical_event_id").Unique().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (CaptureSource) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "entity_id", "source_key").Unique(),
		index.Fields("group_id", "digest"),
		index.Fields("attachment_id"),
		index.Fields("document_id"),
		index.Fields("usage_reading_id").Unique(),
		index.Fields("service_visit_id").Unique(),
		index.Fields("historical_event_id").Unique(),
	}
}

func (CaptureSource) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Checks(map[string]string{
		"capture_source_one_target": "((CASE WHEN usage_reading_id IS NULL THEN 0 ELSE 1 END + CASE WHEN service_visit_id IS NULL THEN 0 ELSE 1 END + CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END + CASE WHEN item_disposition THEN 1 ELSE 0 END) = 1 AND (NOT item_disposition OR task = 'csv'))",
	})}
}
