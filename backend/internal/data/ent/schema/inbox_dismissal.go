package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// InboxDismissal stores only a source-qualified ID, never a snapshot of the item.
type InboxDismissal struct{ ent.Schema }

func (InboxDismissal) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (InboxDismissal) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("dismissed_by", uuid.UUID{}),
		field.Time("until").Optional().Nillable(),
		field.String("entry_id").NotEmpty().MaxLen(96).Immutable(),
	}
}
func (InboxDismissal) Edges() []ent.Edge {
	return []ent.Edge{enrichGroupEdge("inbox_dismissals_groups_group")}
}
func (InboxDismissal) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "entry_id").Unique().StorageKey("inbox_dismissals_group_entry")}
}
