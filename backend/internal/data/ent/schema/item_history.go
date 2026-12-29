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

// ItemHistory is one recorded change to an item: who or what made it, which
// field, and the value before and after. Rows are written in the transaction
// that makes the change, are kept indefinitely, and are deleted with the item.
type ItemHistory struct{ ent.Schema }

func (ItemHistory) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}}
}

func (ItemHistory) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		// Every row written by one operation shares a change set.
		field.UUID("change_set", uuid.UUID{}).Immutable(),
		// The principal: user, api_key, enrichment or system.
		field.String("actor_kind").MaxLen(16).Immutable(),
		// Where the change came from: web, api, mcp, enrichment or system.
		field.String("actor_origin").MaxLen(16).Default("system").Immutable(),
		// A plain column with no foreign key: archives carry no user IDs, so a
		// restored row has NULL here and actor_label keeps the name.
		field.UUID("actor_user_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("actor_label").MaxLen(255).Default("").Immutable(),
		// Enrichment only. Runs are not in archives, so restore clears both.
		field.UUID("run_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.UUID("attempt_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.String("kind").MaxLen(24).Immutable(),
		// The API field name (modelNumber, not model_number), or a custom field's name.
		field.Text("field").Default("").Immutable(),
		// JSON. Labels and scalars, never row IDs.
		field.Text("old_value").Default("null").Immutable(),
		field.Text("new_value").Default("null").Immutable(),
		// The custom field, tag, attachment, parent or location the row is about.
		field.UUID("ref_id", uuid.UUID{}).Optional().Nillable().Immutable(),
		field.Text("ref_label").Default("").Immutable(),
		// Why the change was allowed, for example move_ai_researched.
		field.String("basis").MaxLen(32).Default("").Immutable(),
		// JSON evidence source for an enrichment change.
		field.Text("source").Default("").Immutable(),
		// True on rows restored from an archive.
		field.Bool("imported").Default(false).Immutable(),
	}
}

// Both relations are unidirectional, as on ItemEditReceipt, so no inverse
// builder can reparent a history row.
func (ItemHistory) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
			StorageKey(edge.Symbol("item_histories_groups_group")).
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().
			StorageKey(edge.Symbol("item_histories_entities_entity")).
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (ItemHistory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "created_at", "id").StorageKey("item_history_entity"),
		index.Fields("group_id", "run_id").StorageKey("item_history_run"),
	}
}
