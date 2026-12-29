-- +goose Up
-- No rows are created on upgrade. A nonzero active_revision permanently
-- distinguishes migrated collections, even while the operator disables AI.
CREATE TABLE ai_settings (
    group_id uuid PRIMARY KEY NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    version bigint NOT NULL DEFAULT 0,
    active_revision bigint NOT NULL DEFAULT 0,
    previous_revision bigint NOT NULL DEFAULT 0,
    previous_until bigint NOT NULL DEFAULT 0,
    pending_revision bigint NOT NULL DEFAULT 0,
    draft text NOT NULL DEFAULT '{}',
    disabled text NOT NULL DEFAULT '[]'
);

CREATE TABLE ai_revisions (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    revision bigint NOT NULL,
    published_at bigint NOT NULL,
    config text NOT NULL,
    PRIMARY KEY(group_id, revision)
);

-- Encrypted with authenticated scope and a key supplied outside the DB.
CREATE TABLE ai_secrets (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    connection_id text NOT NULL,
    version bigint NOT NULL,
    destination text NOT NULL,
    ciphertext text NOT NULL,
    revoked bigint NOT NULL DEFAULT 0,
    PRIMARY KEY(group_id, connection_id, version)
);

CREATE TABLE ai_probes (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    profile_id text NOT NULL,
    scope text NOT NULL,
    evidence text NOT NULL,
    tested_at bigint NOT NULL,
    PRIMARY KEY(group_id, profile_id, scope)
);

-- The scope binds endpoint, account, policy and credential versions.
CREATE TABLE ai_catalogs (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    connection_id text NOT NULL,
    scope text NOT NULL,
    snapshot text NOT NULL DEFAULT '[]',
    last_success bigint NOT NULL DEFAULT 0,
    retry_at bigint NOT NULL DEFAULT 0,
    refresh_at bigint NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT '',
    lease text NOT NULL DEFAULT '',
    lease_until bigint NOT NULL DEFAULT 0,
    PRIMARY KEY(group_id, connection_id, scope)
);

CREATE TABLE ai_metadata (
    version text PRIMARY KEY NOT NULL,
    fetched_at bigint NOT NULL,
    snapshot text NOT NULL
);

CREATE TABLE ai_audit (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    id uuid NOT NULL,
    actor uuid NOT NULL,
    occurred_at bigint NOT NULL,
    revision bigint NOT NULL,
    action text NOT NULL,
    changes text NOT NULL,
    result text NOT NULL,
    PRIMARY KEY(group_id, id)
);
CREATE INDEX ai_audit_by_time ON ai_audit(group_id, occurred_at);

CREATE TABLE ai_index_jobs (
    group_id uuid NOT NULL,
    revision bigint NOT NULL,
    request_key text NOT NULL,
    status text NOT NULL,
    lease text NOT NULL DEFAULT '',
    lease_until bigint NOT NULL DEFAULT 0,
    retry_at bigint NOT NULL DEFAULT 0,
    failure text NOT NULL DEFAULT '',
    progress text NOT NULL DEFAULT '{}',
    PRIMARY KEY(group_id, revision),
    UNIQUE(group_id, request_key),
    FOREIGN KEY(group_id, revision) REFERENCES ai_revisions(group_id, revision) ON DELETE CASCADE
);

-- Shared deployment and principal ceilings must survive deleting a group.
-- Scopes contain opaque counter identities only.
CREATE TABLE ai_allowances (
    period text NOT NULL,
    scope text NOT NULL,
    amount bigint NOT NULL CHECK(amount >= 0),
    PRIMARY KEY(period, scope)
);

CREATE TABLE ai_usage (
    group_id uuid NOT NULL REFERENCES ai_settings(group_id) ON DELETE CASCADE,
    day text NOT NULL,
    principal uuid NOT NULL,
    feature text NOT NULL,
    profile_id text NOT NULL,
    reserved bigint NOT NULL DEFAULT 0,
    attempts bigint NOT NULL DEFAULT 0,
    retries bigint NOT NULL DEFAULT 0,
    errors bigint NOT NULL DEFAULT 0,
    latency_ms bigint NOT NULL DEFAULT 0,
    input_tokens bigint NOT NULL DEFAULT 0,
    output_tokens bigint NOT NULL DEFAULT 0,
    cost_micros bigint NOT NULL DEFAULT 0,
    unknown_cost bigint NOT NULL DEFAULT 0,
    PRIMARY KEY(group_id, day, principal, feature, profile_id)
);

-- +goose Down
DROP TABLE ai_usage;
DROP TABLE ai_allowances;
DROP TABLE ai_index_jobs;
DROP TABLE ai_audit;
DROP TABLE ai_metadata;
DROP TABLE ai_catalogs;
DROP TABLE ai_probes;
DROP TABLE ai_secrets;
DROP TABLE ai_revisions;
DROP TABLE ai_settings;
