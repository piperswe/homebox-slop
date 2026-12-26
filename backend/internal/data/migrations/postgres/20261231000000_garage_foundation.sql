-- +goose Up
ALTER TABLE exports ADD COLUMN confirmed_import_currency varchar(10) NOT NULL DEFAULT '';
ALTER TABLE groups ADD COLUMN garage_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE groups ADD COLUMN garage_time_zone varchar(128) NOT NULL DEFAULT 'UTC';
ALTER TABLE groups ADD COLUMN garage_effects_paused boolean NOT NULL DEFAULT true;
CREATE UNIQUE INDEX groups_id_currency ON groups(id, currency);

CREATE TABLE garage_command_receipts (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    caller varchar(255) NOT NULL,
    command varchar(100) NOT NULL,
    request_key varchar(255) NOT NULL,
    payload_digest varchar(128) NOT NULL,
    result_ref varchar(255) NOT NULL,
    expires_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX garagecommandreceipt_group_id_caller_command_request_key ON garage_command_receipts(group_id, caller, command, request_key);
CREATE INDEX garagecommandreceipt_expires_at ON garage_command_receipts(expires_at);

CREATE TABLE garage_corrections (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    actor_id uuid REFERENCES users(id) ON DELETE SET NULL,
    actor_label varchar(255) NOT NULL,
    historical boolean NOT NULL DEFAULT false,
    reason varchar(2000) NOT NULL,
    old_value text NOT NULL,
    new_value text NOT NULL
);
CREATE INDEX garagecorrection_entity_id_created_at ON garage_corrections(entity_id, created_at);

CREATE TABLE attachment_cleanup_jobs (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    path text NOT NULL UNIQUE,
    run_after timestamptz NOT NULL
);
CREATE INDEX attachmentcleanupjob_run_after ON attachment_cleanup_jobs(run_after);

-- +goose Down
DROP INDEX groups_id_currency;
ALTER TABLE exports DROP COLUMN confirmed_import_currency;
DROP TABLE attachment_cleanup_jobs;
DROP TABLE garage_corrections;
DROP TABLE garage_command_receipts;
ALTER TABLE groups DROP COLUMN garage_effects_paused;
ALTER TABLE groups DROP COLUMN garage_time_zone;
ALTER TABLE groups DROP COLUMN garage_enabled;
