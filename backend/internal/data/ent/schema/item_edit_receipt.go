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

// ItemEditReceipt is local retry state. It is intentionally absent from backups.
type ItemEditReceipt struct{ ent.Schema }

func (ItemEditReceipt) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}}
}

func (ItemEditReceipt) Fields() []ent.Field {
	return []ent.Field{
		field.String("caller").NotEmpty().MaxLen(255).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("request_key").NotEmpty().MaxLen(128).Immutable(),
		field.String("payload_digest").NotEmpty().MaxLen(64).Immutable(),
		field.String("result_ref").NotEmpty().Immutable(),
		field.Bool("pending").Default(true),
		field.Time("expires_at").Immutable(),
		field.UUID("group_id", uuid.UUID{}).Immutable(),
	}
}

// Keep the relation unidirectional: an inverse Group create/add builder could
// otherwise reparent a receipt even when the receipt-side edge is immutable.
func (ItemEditReceipt) Edges() []ent.Edge {
	return []ent.Edge{edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
		StorageKey(edge.Symbol("item_edit_receipts_groups_group")).
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})}
}

func (ItemEditReceipt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "entity_id", "caller", "request_key").Unique().StorageKey("item_edit_scope"),
		index.Fields("pending", "expires_at").StorageKey("item_edit_expiry"),
	}
}
