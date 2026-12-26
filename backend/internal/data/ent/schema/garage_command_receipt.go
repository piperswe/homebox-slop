package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// GarageCommandReceipt is local retry state. It is intentionally absent from backups.
type GarageCommandReceipt struct{ ent.Schema }

func (GarageCommandReceipt) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}, GroupMixin{ref: "garage_command_receipts", field: "group_id"}}
}

func (GarageCommandReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.String("caller").NotEmpty().MaxLen(255).Immutable(),
		field.String("command").NotEmpty().MaxLen(100).Immutable(),
		field.String("request_key").NotEmpty().MaxLen(255).Immutable(),
		field.String("payload_digest").NotEmpty().MaxLen(128).Immutable(),
		field.String("result_ref").NotEmpty().MaxLen(255).Immutable(),
		field.Time("expires_at").Immutable(),
	}
}

func (GarageCommandReceipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "caller", "command", "request_key").Unique(),
		index.Fields("expires_at"),
	}
}
