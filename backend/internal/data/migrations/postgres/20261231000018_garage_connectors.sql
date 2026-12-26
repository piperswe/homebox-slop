-- +goose Up
CREATE TABLE garage_connector_grants (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    meter_id uuid REFERENCES usage_meters(id) ON DELETE CASCADE,
    source varchar(32) NOT NULL CHECK (source IN ('bmw-cardata', 'elm327-obd2')),
    allow_readings boolean NOT NULL,
    allow_summary boolean NOT NULL,
    secret_digest bytea,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_sync_at timestamptz,
    source_clock timestamptz,
    rate_window timestamptz,
    rate_count integer NOT NULL DEFAULT 0 CHECK (rate_count BETWEEN 0 AND 12),
    CHECK ((source = 'bmw-cardata' AND meter_id IS NOT NULL AND (allow_readings OR allow_summary))
        OR (source = 'elm327-obd2' AND meter_id IS NULL AND NOT allow_readings AND NOT allow_summary))
);
CREATE UNIQUE INDEX garageconnectorgrant_entity_id_source ON garage_connector_grants(entity_id, source);
CREATE UNIQUE INDEX garageconnectorgrant_secret_digest ON garage_connector_grants(secret_digest);
CREATE INDEX garageconnectorgrant_group_id ON garage_connector_grants(group_id);
CREATE INDEX garageconnectorgrant_meter_id ON garage_connector_grants(meter_id);

CREATE TABLE garage_connector_drafts (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    grant_id uuid NOT NULL REFERENCES garage_connector_grants(id) ON DELETE CASCADE,
    fingerprint varchar(64) NOT NULL CHECK (length(fingerprint) = 64),
    observed_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    value varchar(20) NOT NULL DEFAULT '',
    unit varchar(2) NOT NULL DEFAULT '',
    codes jsonb,
    reason varchar(16) NOT NULL CHECK (reason IN ('diagnostics', 'stale', 'reset', 'jump')),
    state varchar(16) NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'dismissed', 'confirmed')),
    CHECK ((reason = 'diagnostics' AND codes IS NOT NULL AND value = '' AND unit = '')
        OR (reason <> 'diagnostics' AND codes IS NULL AND length(value) > 0 AND unit IN ('km', 'mi')))
);
CREATE UNIQUE INDEX garageconnectordraft_grant_id_fingerprint ON garage_connector_drafts(grant_id, fingerprint);
CREATE INDEX garageconnectordraft_expires_at ON garage_connector_drafts(expires_at);

-- +goose Down
DROP TABLE garage_connector_drafts;
DROP TABLE garage_connector_grants;
