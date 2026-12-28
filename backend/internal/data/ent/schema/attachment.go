package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// Attachment holds the schema definition for the Attachment entity.
type Attachment struct {
	ent.Schema
}

func (Attachment) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

// Fields of the Attachment.
func (Attachment) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("type").Values(attachmentcatalog.StorageValues()...).Default("attachment"),
		field.UUID("custom_category_id", uuid.UUID{}).Optional().Nillable(),
		field.String("filename").Optional().Nillable(),
		field.String("legacy_filename").Optional().Nillable(),
		field.Bool("title_is_default").Default(false),
		field.String("sha256").MaxLen(64).Optional().Nillable(),
		field.Int64("size").NonNegative().Optional().Nillable(),
		field.Int("revision").Positive().Default(1),
		field.String("description").Default("").MaxLen(4000),
		field.String("document_date").Default("").MaxLen(10),
		field.String("date_kind").Default("").MaxLen(16),
		field.String("version").Default("").MaxLen(128),
		field.Int("metadata_version").Default(1),
		field.Text("metadata").Default("{}"),
		field.Bool("primary").Default(false),
		field.String("title").Default(""),
		field.String("path").Default(""),
		field.String("mime_type").Default("application/octet-stream"),
	}
}

// Edges of the Attachment.
func (Attachment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("entity", Entity.Type).
			Ref("attachments").
			Unique(),
		edge.To("custom_category", AttachmentCategory.Type).Field("custom_category_id").Unique().
			Annotations(entsql.Annotation{OnDelete: entsql.NoAction}),
		edge.To("thumbnail", Attachment.Type).
			Unique(),
	}
}

func (Attachment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("sha256").Edges("entity").StorageKey("attachment_entity_digest"),
		index.Fields("custom_category_id").StorageKey("attachment_category_lookup"),
		index.Fields("type").Edges("entity").StorageKey("attachment_entity_type"),
	}
}
