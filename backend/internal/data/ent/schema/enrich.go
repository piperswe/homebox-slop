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

// enrichGroupEdge is the one-directional, immutable edge every enrichment
// table has to its collection. It is unidirectional so that no Group builder
// can reparent a row.
func enrichGroupEdge(symbol string) ent.Edge {
	return edge.To("group", Group.Type).Field("group_id").Unique().Required().Immutable().
		StorageKey(edge.Symbol(symbol)).
		Annotations(entsql.Annotation{OnDelete: entsql.Cascade})
}

// EnrichSettings is one collection's enrichment configuration. It stays on
// the instance and is intentionally absent from backups.
type EnrichSettings struct{ ent.Schema }

func (EnrichSettings) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_settings"}}
}

func (EnrichSettings) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}}
}

func (EnrichSettings) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		// version is the optimistic concurrency token for owner edits.
		field.Int("version").Default(1),
		// body is the JSON settings document.
		field.Text("body").Default("{}"),
		// parallelism is a column so the run claim can read it under the row lock.
		field.Int("parallelism").Default(2),
	}
}

func (EnrichSettings) Edges() []ent.Edge {
	return []ent.Edge{enrichGroupEdge("enrich_settings_groups_group")}
}

func (EnrichSettings) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id").Unique().StorageKey("enrich_settings_group")}
}

// EnrichSecret is one sealed research-source key of a collection. The bytes
// are encrypted outside the database. It is intentionally absent from backups.
type EnrichSecret struct{ ent.Schema }

func (EnrichSecret) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_secrets"}}
}

func (EnrichSecret) Mixin() []ent.Mixin {
	return []ent.Mixin{mixins.BaseMixin{}}
}

func (EnrichSecret) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("name").NotEmpty().MaxLen(64).Immutable(),
		field.Bytes("sealed").NotEmpty().Sensitive(),
		field.Int("version").Default(1),
	}
}

func (EnrichSecret) Edges() []ent.Edge {
	return []ent.Edge{enrichGroupEdge("enrich_secrets_groups_group")}
}

func (EnrichSecret) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "name").Unique().StorageKey("enrich_secrets_name")}
}
