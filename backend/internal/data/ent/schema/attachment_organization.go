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

type AttachmentCategory struct{ ent.Schema }

func (AttachmentCategory) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (AttachmentCategory) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("name").NotEmpty().MaxLen(100),
		field.String("name_key").NotEmpty().MaxLen(400),
		field.String("catalog_group").NotEmpty().MaxLen(32),
		field.Bool("archived").Default(false),
		field.Int("revision").Positive().Default(1),
	}
}
func (AttachmentCategory) Edges() []ent.Edge {
	return []ent.Edge{edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})}
}
func (AttachmentCategory) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "name_key").Unique().StorageKey("attachment_category_group_name")}
}

type AttachmentPreference struct{ ent.Schema }

func (AttachmentPreference) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (AttachmentPreference) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("user_id", uuid.UUID{}).Immutable(),
		field.Int("revision").Positive().Default(1),
		field.Text("favorites").Default("[]"),
		field.Text("hidden").Default("[]"),
	}
}
func (AttachmentPreference) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("user", User.Type).Field("user_id").Unique().Required().Immutable().
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (AttachmentPreference) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "user_id").Unique().StorageKey("attachment_preference_member")}
}

type AttachmentTarget struct{ ent.Schema }

func (AttachmentTarget) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (AttachmentTarget) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("attachment_id", uuid.UUID{}).Immutable(),
		field.String("target_key").NotEmpty().MaxLen(64).Immutable(),
		field.String("platform").Default("").MaxLen(32),
		field.String("os").Default("").MaxLen(32),
		field.String("architecture").Default("").MaxLen(32),
		field.String("os_version").Default("").MaxLen(128),
		field.Text("detail").Default("{}"),
	}
}
func (AttachmentTarget) Edges() []ent.Edge {
	return []ent.Edge{edge.To("attachment", Attachment.Type).Field("attachment_id").Unique().Required().Immutable().
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})}
}
func (AttachmentTarget) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("attachment_id", "target_key").Unique().StorageKey("attachment_target_distinct"),
		index.Fields("platform", "os", "architecture", "os_version", "attachment_id").StorageKey("attachment_target_filter"),
	}
}

type AttachmentUploadReceipt struct{ ent.Schema }

func (AttachmentUploadReceipt) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (AttachmentUploadReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("principal").NotEmpty().MaxLen(255).Immutable(),
		field.String("operation").NotEmpty().MaxLen(32).Immutable(),
		field.String("request_key").NotEmpty().MaxLen(255).Immutable(),
		field.String("payload_digest").NotEmpty().MaxLen(64).Immutable(),
		field.UUID("result_id", uuid.UUID{}).Immutable(),
		field.Bool("deduplicated").Immutable(),
		field.JSON("differences", []string{}).Optional().Immutable(),
		field.Bool("original_filename_unknown").Default(false).Immutable(),
		field.Time("expires_at").Immutable(),
	}
}
func (AttachmentUploadReceipt) Edges() []ent.Edge {
	return []ent.Edge{edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})}
}
func (AttachmentUploadReceipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "entity_id", "principal", "operation", "request_key").Unique().StorageKey("attachment_upload_request"),
		index.Fields("expires_at").StorageKey("attachment_upload_expiry"),
	}
}
