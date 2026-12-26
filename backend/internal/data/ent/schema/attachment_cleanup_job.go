package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// AttachmentCleanupJob owns a storage key independently of collection lifetime.
type AttachmentCleanupJob struct{ ent.Schema }

func (AttachmentCleanupJob) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }

func (AttachmentCleanupJob) Fields() []ent.Field {
	return []ent.Field{
		field.String("path").NotEmpty().Unique().Immutable(),
		field.Time("run_after"),
		field.UUID("claim_token", uuid.UUID{}).Optional().Nillable(),
	}
}

func (AttachmentCleanupJob) Indexes() []ent.Index {
	return []ent.Index{index.Fields("run_after")}
}
