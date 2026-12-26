package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// AttachmentExportPin delays cleanup for one collection during a bounded
// export. No collection or job FK may remove the pin while bytes are in use.
type AttachmentExportPin struct{ ent.Schema }

func (AttachmentExportPin) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (AttachmentExportPin) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.Time("expires_at").Immutable(),
	}
}

func (AttachmentExportPin) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "expires_at"), index.Fields("expires_at")}
}
