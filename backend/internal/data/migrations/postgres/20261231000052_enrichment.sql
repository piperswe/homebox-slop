-- +goose Up
CREATE TABLE enrich_batches (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_batches_group REFERENCES "groups"(id) ON DELETE CASCADE,
    initiator_user_id uuid NOT NULL,
    credential_kind varchar(16) NOT NULL DEFAULT 'session',
    credential_id uuid,
    scopes text NOT NULL DEFAULT '[]',
    cable_access boolean NOT NULL DEFAULT false,
    identifier_access boolean NOT NULL DEFAULT false,
    state varchar(16) NOT NULL DEFAULT 'running',
    pause_reason varchar(64) NOT NULL DEFAULT '',
    dry_run boolean NOT NULL DEFAULT false,
    silent boolean NOT NULL DEFAULT false,
    force boolean NOT NULL DEFAULT false,
    explicit boolean NOT NULL DEFAULT false,
    stages text NOT NULL DEFAULT '[]',
    profiles text NOT NULL DEFAULT '{}',
    total bigint NOT NULL DEFAULT 0,
    notified_at timestamptz,
    finished_at timestamptz
);
CREATE INDEX enrich_batches_group_id_created_at ON enrich_batches (group_id, created_at);

CREATE TABLE enrich_runs (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_runs_group REFERENCES "groups"(id) ON DELETE CASCADE,
    batch_id uuid NOT NULL CONSTRAINT enrich_runs_batch_id REFERENCES enrich_batches(id) ON DELETE CASCADE,
    entity_id uuid CONSTRAINT enrich_runs_entity_id REFERENCES entities(id) ON DELETE SET NULL,
    entity_name varchar(255) NOT NULL DEFAULT '',
    position bigint NOT NULL DEFAULT 0,
    state varchar(16) NOT NULL DEFAULT 'queued',
    skip_reason varchar(255) NOT NULL DEFAULT '',
    identity text NOT NULL DEFAULT 'null',
    observations bytea,
    outcome text NOT NULL DEFAULT 'null',
    claim_token uuid,
    lease_until timestamptz,
    started_at timestamptz,
    finished_at timestamptz,
    requeue_pending boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX enrich_runs_batch_id_position ON enrich_runs (batch_id, position);
CREATE INDEX enrich_runs_state_lease_until ON enrich_runs (state, lease_until);
CREATE INDEX enrich_runs_group_id_entity_id ON enrich_runs (group_id, entity_id);
CREATE UNIQUE INDEX enrich_runs_entity_id ON enrich_runs (entity_id) WHERE state = 'running';

CREATE TABLE enrich_stage_rows (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_stage_rows_group REFERENCES "groups"(id) ON DELETE CASCADE,
    run_id uuid NOT NULL CONSTRAINT enrich_stage_rows_run_id REFERENCES enrich_runs(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL DEFAULT '',
    state varchar(20) NOT NULL DEFAULT 'queued',
    reason text NOT NULL DEFAULT '',
    level varchar(8) NOT NULL DEFAULT '',
    fingerprint varchar(64) NOT NULL DEFAULT '',
    attempts bigint NOT NULL DEFAULT 0,
    result text NOT NULL DEFAULT 'null',
    decision text NOT NULL DEFAULT 'null',
    applied boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX enrich_stage_rows_run_id_stage ON enrich_stage_rows (run_id, stage);

CREATE TABLE enrich_attempts (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_attempts_group REFERENCES "groups"(id) ON DELETE CASCADE,
    run_id uuid NOT NULL CONSTRAINT enrich_attempts_run_id REFERENCES enrich_runs(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL CONSTRAINT enrich_attempts_entity_id REFERENCES entities(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL DEFAULT '',
    profile varchar(64) NOT NULL DEFAULT '',
    escalated boolean NOT NULL DEFAULT false,
    state varchar(20) NOT NULL DEFAULT 'running',
    reason text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    turns bigint NOT NULL DEFAULT 0,
    input_tokens bigint NOT NULL DEFAULT 0,
    output_tokens bigint NOT NULL DEFAULT 0,
    cost_micros bigint NOT NULL DEFAULT 0,
    cost_known boolean NOT NULL DEFAULT false,
    started_at timestamptz,
    finished_at timestamptz
);
CREATE INDEX enrich_attempts_run_id_stage ON enrich_attempts (run_id, stage);
CREATE INDEX enrich_attempts_entity_id ON enrich_attempts (entity_id);

CREATE TABLE enrich_transcript_events (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_transcript_events_group REFERENCES "groups"(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL CONSTRAINT enrich_transcript_events_attempt_id REFERENCES enrich_attempts(id) ON DELETE CASCADE,
    position bigint NOT NULL DEFAULT 0,
    kind varchar(64) NOT NULL DEFAULT '',
    payload text NOT NULL DEFAULT 'null',
    restricted boolean NOT NULL DEFAULT false,
    size bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX enrich_transcript_events_attempt_id_position ON enrich_transcript_events (attempt_id, position);

CREATE TABLE enrich_questions (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_questions_group REFERENCES "groups"(id) ON DELETE CASCADE,
    run_id uuid NOT NULL CONSTRAINT enrich_questions_run_id REFERENCES enrich_runs(id) ON DELETE CASCADE,
    attempt_id uuid NOT NULL,
    entity_id uuid NOT NULL CONSTRAINT enrich_questions_entity_id REFERENCES entities(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL DEFAULT '',
    key varchar(160) NOT NULL DEFAULT '',
    kind varchar(32) NOT NULL DEFAULT '',
    subject text NOT NULL DEFAULT '',
    prompt text NOT NULL DEFAULT '',
    current_value text NOT NULL DEFAULT 'null',
    proposed_value text NOT NULL DEFAULT 'null',
    change text NOT NULL DEFAULT 'null',
    evidence text NOT NULL DEFAULT '[]',
    choices text NOT NULL DEFAULT '[]',
    state varchar(16) NOT NULL DEFAULT 'open',
    answer varchar(32) NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    answered_by uuid,
    answered_at timestamptz
);
CREATE UNIQUE INDEX enrich_questions_run_id_key ON enrich_questions (run_id, key);
CREATE INDEX enrich_questions_group_id_state ON enrich_questions (group_id, state);
CREATE INDEX enrich_questions_entity_id_key_state ON enrich_questions (entity_id, key, state);

CREATE TABLE enrich_memory (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_memory_group REFERENCES "groups"(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL CONSTRAINT enrich_memory_entity_id REFERENCES entities(id) ON DELETE CASCADE,
    stage varchar(16) NOT NULL DEFAULT '',
    state varchar(20) NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    fingerprint varchar(64) NOT NULL DEFAULT '',
    attempt_id uuid,
    output text NOT NULL DEFAULT 'null',
    secrets bytea
);
CREATE UNIQUE INDEX enrich_memory_entity_id_stage ON enrich_memory (entity_id, stage);

CREATE TABLE enrich_reservations (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_reservations_group REFERENCES "groups"(id) ON DELETE CASCADE,
    batch_id uuid NOT NULL CONSTRAINT enrich_reservations_batch_id REFERENCES enrich_batches(id) ON DELETE CASCADE,
    run_id uuid,
    attempt_id uuid,
    kind varchar(16) NOT NULL DEFAULT '',
    reserved_micros bigint NOT NULL DEFAULT 0,
    settled_micros bigint,
    cost_known boolean NOT NULL DEFAULT false,
    reaped boolean NOT NULL DEFAULT false
);
CREATE INDEX enrich_reservations_group_id_created_at ON enrich_reservations (group_id, created_at);
CREATE INDEX enrich_reservations_batch_id ON enrich_reservations (batch_id);
CREATE INDEX enrich_reservations_run_id ON enrich_reservations (run_id);

CREATE TABLE enrich_notifications (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_notifications_group REFERENCES "groups"(id) ON DELETE CASCADE,
    batch_id uuid NOT NULL CONSTRAINT enrich_notifications_batch_id REFERENCES enrich_batches(id) ON DELETE CASCADE,
    notifier_id uuid NOT NULL,
    state varchar(16) NOT NULL DEFAULT 'pending',
    claimed_at timestamptz,
    sent_at timestamptz,
    attempts bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX enrich_notifications_batch_id_notifier_id ON enrich_notifications (batch_id, notifier_id);
CREATE INDEX enrich_notifications_state_claimed_at ON enrich_notifications (state, claimed_at);

-- +goose Down
DROP TABLE enrich_notifications;
DROP TABLE enrich_reservations;
DROP TABLE enrich_memory;
DROP TABLE enrich_questions;
DROP TABLE enrich_transcript_events;
DROP TABLE enrich_attempts;
DROP TABLE enrich_stage_rows;
DROP TABLE enrich_runs;
DROP TABLE enrich_batches;
