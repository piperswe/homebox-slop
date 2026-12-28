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

// GarageCommandReceipt is local retry state. It is intentionally absent from backups.
type GarageCommandReceipt struct{ ent.Schema }

func (GarageCommandReceipt) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}}
}

func (GarageCommandReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.String("caller").NotEmpty().MaxLen(255).Immutable(),
		field.String("command").NotEmpty().MaxLen(100).Immutable(),
		field.String("request_key").NotEmpty().MaxLen(255).Immutable(),
		field.String("payload_digest").NotEmpty().MaxLen(128).Immutable(),
		field.String("result_ref").NotEmpty().MaxLen(255).Immutable(),
		field.Time("expires_at").Immutable(),
		field.UUID("group_id", uuid.UUID{}).Immutable(),
	}
}

// Keep the relation unidirectional: an inverse Group create/add builder could
// otherwise reparent a receipt even when the receipt-side edge is immutable.
func (GarageCommandReceipt) Edges() []ent.Edge {
	return []ent.Edge{edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
		StorageKey(edge.Symbol("garage_command_receipts_groups_garage_command_receipts")).
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})}
}

func (GarageCommandReceipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "caller", "command", "request_key").Unique(),
		index.Fields("expires_at"),
	}
}
