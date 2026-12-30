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

type EnrichBatch struct{ ent.Schema }

func (EnrichBatch) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_batches"}}
}
func (EnrichBatch) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichBatch) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("initiator_user_id", uuid.UUID{}).Immutable(),
		field.String("credential_kind").MaxLen(16).Default("session"),
		field.UUID("credential_id", uuid.UUID{}).Optional().Nillable(),
		field.Text("scopes").Default("[]"),
		field.Bool("cable_access").Default(false),
		field.Bool("identifier_access").Default(false),
		field.String("state").MaxLen(16).Default("running"),
		field.String("pause_reason").MaxLen(64).Default(""),
		field.Bool("dry_run").Default(false),
		field.Bool("silent").Default(false),
		field.Bool("force").Default(false),
		field.Bool("explicit").Default(false),
		field.Text("stages").Default("[]"),
		field.Text("profiles").Default("{}"),
		field.Int("total").Default(0),
		field.Time("notified_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
	}
}
func (EnrichBatch) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_batches_group"),
	}
}
func (EnrichBatch) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "created_at").StorageKey("enrich_batches_group_id_created_at"),
	}
}

type EnrichRun struct{ ent.Schema }

func (EnrichRun) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_runs"}}
}
func (EnrichRun) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichRun) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("batch_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Optional().Nillable(),
		field.String("entity_name").MaxLen(255).Default(""),
		field.Int("position").Default(0),
		field.String("state").MaxLen(16).Default("queued"),
		field.String("skip_reason").MaxLen(255).Default(""),
		field.Text("identity").Default("null"),
		field.Bytes("observations").Optional().Sensitive(),
		field.Text("outcome").Default("null"),
		field.UUID("claim_token", uuid.UUID{}).Optional().Nillable(),
		field.Time("lease_until").Optional().Nillable(),
		field.Time("started_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
		field.Bool("requeue_pending").Default(false),
	}
}
func (EnrichRun) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_runs_group"),
		edge.To("batch", EnrichBatch.Type).Field("batch_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_runs_batch_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().StorageKey(edge.Symbol("enrich_runs_entity_id")).Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}
func (EnrichRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("batch_id", "position").Unique().StorageKey("enrich_runs_batch_id_position"),
		index.Fields("state", "lease_until").StorageKey("enrich_runs_state_lease_until"),
		index.Fields("group_id", "entity_id").StorageKey("enrich_runs_group_id_entity_id"),
		index.Fields("entity_id").Unique().StorageKey("enrich_runs_entity_id").Annotations(entsql.IndexWhere("state = 'running'")),
	}
}

type EnrichStageRow struct{ ent.Schema }

func (EnrichStageRow) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_stage_rows"}}
}
func (EnrichStageRow) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichStageRow) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("run_id", uuid.UUID{}).Immutable(),
		field.String("stage").MaxLen(16).Default(""),
		field.String("state").MaxLen(20).Default("queued"),
		field.Text("reason").Default(""),
		field.String("level").MaxLen(8).Default(""),
		field.String("fingerprint").MaxLen(64).Default(""),
		field.Int("attempts").Default(0),
		field.Text("result").Default("null"),
		field.Text("decision").Default("null"),
		field.Bool("applied").Default(false),
	}
}
func (EnrichStageRow) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_stage_rows_group"),
		edge.To("run", EnrichRun.Type).Field("run_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_stage_rows_run_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichStageRow) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("run_id", "stage").Unique().StorageKey("enrich_stage_rows_run_id_stage"),
	}
}

type EnrichAttempt struct{ ent.Schema }

func (EnrichAttempt) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_attempts"}}
}
func (EnrichAttempt) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichAttempt) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("run_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("stage").MaxLen(16).Default(""),
		field.String("profile").MaxLen(64).Default(""),
		field.Bool("escalated").Default(false),
		field.String("state").MaxLen(20).Default("running"),
		field.Text("reason").Default(""),
		field.Text("error").Default(""),
		field.Int("turns").Default(0),
		field.Int64("input_tokens").Default(0),
		field.Int64("output_tokens").Default(0),
		field.Int64("cost_micros").Default(0),
		field.Bool("cost_known").Default(false),
		field.Time("started_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
	}
}
func (EnrichAttempt) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_attempts_group"),
		edge.To("run", EnrichRun.Type).Field("run_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_attempts_run_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_attempts_entity_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichAttempt) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("run_id", "stage").StorageKey("enrich_attempts_run_id_stage"),
		index.Fields("entity_id").StorageKey("enrich_attempts_entity_id"),
	}
}

type EnrichTranscriptEvent struct{ ent.Schema }

func (EnrichTranscriptEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_transcript_events"}}
}
func (EnrichTranscriptEvent) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichTranscriptEvent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("attempt_id", uuid.UUID{}).Immutable(),
		field.Int("position").Default(0),
		field.String("kind").MaxLen(64).Default(""),
		field.Text("payload").Default("null").Sensitive(),
		field.Bool("restricted").Default(false),
		field.Int("size").Default(0),
	}
}
func (EnrichTranscriptEvent) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_transcript_events_group"),
		edge.To("attempt", EnrichAttempt.Type).Field("attempt_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_transcript_events_attempt_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichTranscriptEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("attempt_id", "position").Unique().StorageKey("enrich_transcript_events_attempt_id_position"),
	}
}

type EnrichQuestion struct{ ent.Schema }

func (EnrichQuestion) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_questions"}}
}
func (EnrichQuestion) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichQuestion) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("run_id", uuid.UUID{}).Immutable(),
		field.UUID("attempt_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("stage").MaxLen(16).Default(""),
		field.String("key").MaxLen(160).Default(""),
		field.String("kind").MaxLen(32).Default(""),
		field.Text("subject").Default(""),
		field.Text("prompt").Default(""),
		field.Text("current_value").Default("null"),
		field.Text("proposed_value").Default("null"),
		field.Text("change").Default("null"),
		field.Text("evidence").Default("[]"),
		field.Text("choices").Default("[]"),
		field.String("state").MaxLen(16).Default("open"),
		field.String("answer").MaxLen(32).Default(""),
		field.Text("note").Default(""),
		field.UUID("answered_by", uuid.UUID{}).Optional().Nillable(),
		field.Time("answered_at").Optional().Nillable(),
	}
}
func (EnrichQuestion) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_questions_group"),
		edge.To("run", EnrichRun.Type).Field("run_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_questions_run_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_questions_entity_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichQuestion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("run_id", "key").Unique().StorageKey("enrich_questions_run_id_key"),
		index.Fields("group_id", "state").StorageKey("enrich_questions_group_id_state"),
		index.Fields("entity_id", "key", "state").StorageKey("enrich_questions_entity_id_key_state"),
	}
}

type EnrichMemory struct{ ent.Schema }

func (EnrichMemory) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_memory"}}
}
func (EnrichMemory) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichMemory) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("entity_id", uuid.UUID{}).Immutable(),
		field.String("stage").MaxLen(16).Default(""),
		field.String("state").MaxLen(20).Default(""),
		field.Text("reason").Default(""),
		field.String("fingerprint").MaxLen(64).Default(""),
		field.UUID("attempt_id", uuid.UUID{}).Optional().Nillable(),
		field.Text("output").Default("null"),
		field.Bytes("secrets").Optional().Sensitive(),
	}
}
func (EnrichMemory) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_memory_group"),
		edge.To("entity", Entity.Type).Field("entity_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_memory_entity_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichMemory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "stage").Unique().StorageKey("enrich_memory_entity_id_stage"),
	}
}

type EnrichReservation struct{ ent.Schema }

func (EnrichReservation) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_reservations"}}
}
func (EnrichReservation) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichReservation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("batch_id", uuid.UUID{}).Immutable(),
		field.UUID("run_id", uuid.UUID{}).Optional().Nillable(),
		field.UUID("attempt_id", uuid.UUID{}).Optional().Nillable(),
		field.String("kind").MaxLen(16).Default(""),
		field.Int64("reserved_micros").Default(0),
		field.Int64("settled_micros").Optional().Nillable(),
		field.Bool("cost_known").Default(false),
		field.Bool("reaped").Default(false),
	}
}
func (EnrichReservation) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_reservations_group"),
		edge.To("batch", EnrichBatch.Type).Field("batch_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_reservations_batch_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichReservation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "created_at").StorageKey("enrich_reservations_group_id_created_at"),
		index.Fields("batch_id").StorageKey("enrich_reservations_batch_id"),
		index.Fields("run_id").StorageKey("enrich_reservations_run_id"),
	}
}

type EnrichNotification struct{ ent.Schema }

func (EnrichNotification) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_notifications"}}
}
func (EnrichNotification) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichNotification) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.UUID("batch_id", uuid.UUID{}).Immutable(),
		field.UUID("notifier_id", uuid.UUID{}).Immutable(),
		field.String("state").MaxLen(16).Default("pending"),
		field.Time("claimed_at").Optional().Nillable(),
		field.Time("sent_at").Optional().Nillable(),
		field.Int("attempts").Default(0),
	}
}
func (EnrichNotification) Edges() []ent.Edge {
	return []ent.Edge{
		enrichGroupEdge("enrich_notifications_group"),
		edge.To("batch", EnrichBatch.Type).Field("batch_id").Unique().Required().Immutable().StorageKey(edge.Symbol("enrich_notifications_batch_id")).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}
func (EnrichNotification) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("batch_id", "notifier_id").Unique().StorageKey("enrich_notifications_batch_id_notifier_id"),
		index.Fields("state", "claimed_at").StorageKey("enrich_notifications_state_claimed_at"),
	}
}

// EnrichProductCache stores reusable research within one collection.
type EnrichProductCache struct{ ent.Schema }

func (EnrichProductCache) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "enrich_product_cache"}}
}
func (EnrichProductCache) Mixin() []ent.Mixin { return []ent.Mixin{mixins.BaseMixin{}} }
func (EnrichProductCache) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("group_id", uuid.UUID{}).Immutable(),
		field.String("identity_key").MaxLen(64).Immutable(),
		field.String("stage").MaxLen(16).Immutable(),
		field.Text("body"),
	}
}
func (EnrichProductCache) Edges() []ent.Edge {
	return []ent.Edge{enrichGroupEdge("enrich_product_cache_group")}
}
func (EnrichProductCache) Indexes() []ent.Index {
	return []ent.Index{index.Fields("group_id", "identity_key", "stage").Unique().StorageKey("enrich_product_cache_identity_stage"), index.Fields("updated_at").StorageKey("enrich_product_cache_updated_at")}
}
