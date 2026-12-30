-- +goose Up
-- No rows are created on upgrade: a collection without a settings row reads
-- the defaults. Both tables stay on the instance and out of backups.
CREATE TABLE enrich_settings (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_settings_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    version bigint NOT NULL DEFAULT 1,
    body text NOT NULL DEFAULT '{}',
    parallelism bigint NOT NULL DEFAULT 2
);
CREATE UNIQUE INDEX enrich_settings_group ON enrich_settings (group_id);

-- Sealed with a key supplied outside the database.
CREATE TABLE enrich_secrets (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_secrets_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    sealed bytea NOT NULL,
    version bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX enrich_secrets_name ON enrich_secrets (group_id, name);

-- +goose Down
DROP TABLE enrich_secrets;
DROP TABLE enrich_settings;
