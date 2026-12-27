-- +goose Up
ALTER TABLE groups ADD COLUMN cables_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE user_groups ADD COLUMN cable_read_only boolean NOT NULL DEFAULT false;
ALTER TABLE api_keys ADD COLUMN cable_scope varchar(8) NOT NULL DEFAULT 'none' CHECK (cable_scope IN ('none','read','write'));
ALTER TABLE federated_credentials ADD COLUMN cable_scope varchar(8) NOT NULL DEFAULT 'none' CHECK (cable_scope IN ('none','read','write'));
ALTER TABLE exports ADD COLUMN contains_cables boolean NOT NULL DEFAULT false;
ALTER TABLE exports ADD COLUMN allow_cable_import boolean NOT NULL DEFAULT false;

CREATE TABLE cable_definitions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    registry_key text NOT NULL,
    category text NOT NULL,
    version bigint NOT NULL,
    label text NOT NULL,
    value_kind text NOT NULL,
    unit text NOT NULL,
    specification text NOT NULL,
    retired boolean NOT NULL
);
CREATE INDEX cable_definitions_0 ON cable_definitions(group_id);
CREATE UNIQUE INDEX cable_definitions_1 ON cable_definitions(group_id, registry_key);

CREATE TABLE cable_mating_rules (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    left_key text NOT NULL,
    right_key text NOT NULL,
    requirements text NOT NULL,
    revision bigint NOT NULL
);
CREATE INDEX cable_mating_rules_0 ON cable_mating_rules(group_id);
CREATE UNIQUE INDEX cable_mating_rules_1 ON cable_mating_rules(group_id, left_key, right_key);

CREATE TABLE cable_profiles (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    definition_version bigint NOT NULL,
    revision bigint NOT NULL,
    kind text NOT NULL,
    length_mm bigint,
    length_evidence text NOT NULL,
    colors text NOT NULL,
    construction text NOT NULL,
    shielding text NOT NULL,
    jacket text NOT NULL,
    environment_rating text NOT NULL,
    reserved boolean NOT NULL,
    CHECK (revision > 0 AND definition_version > 0),
    CHECK (length_mm IS NULL OR length_mm > 0)
);
CREATE INDEX cable_profiles_0 ON cable_profiles(group_id);
CREATE UNIQUE INDEX cable_profiles_1 ON cable_profiles(entity_id);
CREATE INDEX cable_profiles_2 ON cable_profiles(group_id, kind, length_mm);

CREATE TABLE cable_endpoints (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    ordinal bigint NOT NULL,
    label text NOT NULL,
    connector_key text NOT NULL,
    termination text NOT NULL,
    subtype text NOT NULL,
    role text NOT NULL,
    details text NOT NULL,
    host_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    photo_id uuid REFERENCES attachments(id) ON DELETE RESTRICT
);
CREATE INDEX cable_endpoints_0 ON cable_endpoints(group_id);
CREATE UNIQUE INDEX cable_endpoints_1 ON cable_endpoints(profile_id, ordinal);
CREATE UNIQUE INDEX cable_endpoints_2 ON cable_endpoints(profile_id, label);
CREATE INDEX cable_endpoints_3 ON cable_endpoints(group_id, connector_key);
CREATE INDEX cable_endpoints_4 ON cable_endpoints(host_id);
CREATE INDEX cable_endpoints_5 ON cable_endpoints(photo_id);

CREATE TABLE cable_configurations (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    label text NOT NULL,
    revision bigint NOT NULL
);
CREATE INDEX cable_configurations_0 ON cable_configurations(group_id);
CREATE INDEX cable_configurations_1 ON cable_configurations(profile_id);

CREATE TABLE cable_tips (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    configuration_id uuid NOT NULL REFERENCES cable_configurations(id) ON DELETE CASCADE,
    interface_id uuid NOT NULL REFERENCES cable_endpoints(id) ON DELETE CASCADE,
    tip_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    snapshot text NOT NULL
);
CREATE INDEX cable_tips_0 ON cable_tips(group_id);
CREATE UNIQUE INDEX cable_tips_1 ON cable_tips(configuration_id, interface_id);
CREATE INDEX cable_tips_2 ON cable_tips(tip_id);

CREATE TABLE cable_paths (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    from_id uuid NOT NULL REFERENCES cable_endpoints(id) ON DELETE CASCADE,
    to_id uuid NOT NULL REFERENCES cable_endpoints(id) ON DELETE CASCADE,
    direction text NOT NULL,
    kind text NOT NULL,
    protocols text NOT NULL,
    mapping text NOT NULL,
    length_mm bigint,
    configuration_id uuid REFERENCES cable_configurations(id) ON DELETE SET NULL,
    CHECK (from_id <> to_id),
    CHECK (length_mm IS NULL OR length_mm > 0)
);
CREATE INDEX cable_paths_0 ON cable_paths(group_id);
CREATE INDEX cable_paths_1 ON cable_paths(profile_id);
CREATE INDEX cable_paths_2 ON cable_paths(from_id, to_id);
CREATE INDEX cable_paths_3 ON cable_paths(configuration_id);

CREATE TABLE cable_channels (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    path_id uuid NOT NULL REFERENCES cable_paths(id) ON DELETE CASCADE,
    signal text NOT NULL,
    input_role text NOT NULL,
    output_role text NOT NULL,
    mapping text NOT NULL
);
CREATE INDEX cable_channels_0 ON cable_channels(group_id);
CREATE INDEX cable_channels_1 ON cable_channels(path_id, signal);

CREATE TABLE cable_converters (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    path_id uuid NOT NULL REFERENCES cable_paths(id) ON DELETE CASCADE,
    input_min_mv bigint,
    input_max_mv bigint,
    output_mv bigint,
    cutoff_mv bigint,
    fuse_ma bigint,
    details text NOT NULL
);
CREATE INDEX cable_converters_0 ON cable_converters(group_id);
CREATE INDEX cable_converters_1 ON cable_converters(path_id);

CREATE TABLE cable_runs (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    observed_at timestamptz NOT NULL,
    method text NOT NULL,
    operator_label text NOT NULL,
    conditions text NOT NULL,
    outcome text NOT NULL,
    raw_text text NOT NULL,
    tester_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    tester_snapshot text NOT NULL,
    corrects_id uuid REFERENCES cable_runs(id) ON DELETE SET NULL
);
CREATE INDEX cable_runs_0 ON cable_runs(group_id);
CREATE INDEX cable_runs_1 ON cable_runs(profile_id, observed_at);
CREATE INDEX cable_runs_2 ON cable_runs(tester_id);

CREATE TABLE cable_evidences (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    run_id uuid REFERENCES cable_runs(id) ON DELETE SET NULL,
    source_class text NOT NULL,
    observed_at timestamptz NOT NULL,
    citation text NOT NULL,
    notes text NOT NULL,
    attachment_id uuid REFERENCES attachments(id) ON DELETE RESTRICT
);
CREATE INDEX cable_evidences_0 ON cable_evidences(group_id);
CREATE INDEX cable_evidences_1 ON cable_evidences(profile_id, source_class);
CREATE INDEX cable_evidences_2 ON cable_evidences(attachment_id);
CREATE INDEX cable_evidences_3 ON cable_evidences(run_id);

CREATE TABLE cable_assertions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    profile_id uuid NOT NULL REFERENCES cable_profiles(id) ON DELETE CASCADE,
    path_id uuid REFERENCES cable_paths(id) ON DELETE SET NULL,
    endpoint_id uuid REFERENCES cable_endpoints(id) ON DELETE SET NULL,
    configuration_id uuid REFERENCES cable_configurations(id) ON DELETE SET NULL,
    channel_id uuid REFERENCES cable_channels(id) ON DELETE SET NULL,
    evidence_id uuid NOT NULL REFERENCES cable_evidences(id) ON DELETE CASCADE,
    property_key text NOT NULL,
    family text NOT NULL,
    version bigint NOT NULL,
    status text NOT NULL,
    value_kind text NOT NULL,
    unit text NOT NULL,
    number_value bigint,
    bool_value boolean,
    key_value text,
    observed_at timestamptz NOT NULL,
    supersedes_id uuid REFERENCES cable_assertions(id) ON DELETE SET NULL,
    is_current boolean NOT NULL,
    CHECK (CASE
        WHEN status IN ('unknown','absent','not_applicable','unreadable','not_attempted','error') OR value_kind IN ('mode','set','range')
            THEN number_value IS NULL AND bool_value IS NULL AND key_value IS NULL
        WHEN status IN ('explicitly_unsupported','pass','fail','inconclusive') AND number_value IS NULL AND bool_value IS NULL AND key_value IS NULL THEN true
        WHEN value_kind = 'number' THEN number_value IS NOT NULL AND bool_value IS NULL AND key_value IS NULL
        WHEN value_kind = 'boolean' THEN number_value IS NULL AND bool_value IS NOT NULL AND key_value IS NULL
        ELSE number_value IS NULL AND bool_value IS NULL AND key_value IS NOT NULL END)
);
CREATE INDEX cable_assertions_0 ON cable_assertions(group_id);
CREATE INDEX cable_assertions_1 ON cable_assertions(profile_id, observed_at);
CREATE INDEX cable_assertions_2 ON cable_assertions(group_id, property_key, is_current, number_value);
CREATE INDEX cable_assertions_3 ON cable_assertions(path_id);
CREATE INDEX cable_assertions_4 ON cable_assertions(configuration_id);
CREATE INDEX cable_assertions_5 ON cable_assertions(evidence_id);

CREATE TABLE cable_values (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    assertion_id uuid NOT NULL REFERENCES cable_assertions(id) ON DELETE CASCADE,
    member_key text,
    width_px bigint,
    height_px bigint,
    refresh_mhz bigint,
    depth_bits bigint,
    hdr text,
    chroma text,
    lower_bound bigint,
    upper_bound bigint,
    lower_inclusive boolean,
    upper_inclusive boolean,
    CHECK (lower_bound <= upper_bound)
);
CREATE INDEX cable_values_0 ON cable_values(group_id);
CREATE INDEX cable_values_1 ON cable_values(assertion_id);
CREATE INDEX cable_values_2 ON cable_values(width_px, height_px, refresh_mhz);

CREATE TABLE cable_stock_movements (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    sequence_no bigint NOT NULL CHECK (sequence_no > 0),
    spool_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    lead_id uuid REFERENCES entities(id) ON DELETE SET NULL,
    snapshot text NOT NULL,
    operation text NOT NULL,
    occurred_at timestamptz NOT NULL,
    delta_mm bigint,
    remaining_mm bigint,
    waste_mm bigint NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    corrects_id uuid REFERENCES cable_stock_movements(id) ON DELETE SET NULL,
    CHECK (remaining_mm >= 0 AND waste_mm >= 0)
);
CREATE INDEX cable_stock_movements_0 ON cable_stock_movements(group_id);
CREATE UNIQUE INDEX cable_stock_movements_1 ON cable_stock_movements(spool_id, sequence_no);
CREATE INDEX cable_stock_movements_2 ON cable_stock_movements(lead_id);

CREATE TABLE cable_ports (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    label text NOT NULL,
    connector_key text NOT NULL,
    termination text NOT NULL,
    role text NOT NULL,
    details text NOT NULL,
    revision bigint NOT NULL
);
CREATE INDEX cable_ports_0 ON cable_ports(group_id);
CREATE INDEX cable_ports_1 ON cable_ports(entity_id);

CREATE TABLE cable_links (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    endpoint_id uuid REFERENCES cable_endpoints(id) ON DELETE SET NULL,
    port_id uuid REFERENCES cable_ports(id) ON DELETE SET NULL,
    configuration_id uuid REFERENCES cable_configurations(id) ON DELETE SET NULL,
    connected_at timestamptz NOT NULL,
    disconnected_at timestamptz,
    snapshot text NOT NULL,
    revision bigint NOT NULL,
    CHECK (disconnected_at IS NOT NULL OR (endpoint_id IS NOT NULL AND port_id IS NOT NULL))
);
CREATE INDEX cable_links_0 ON cable_links(group_id);
CREATE INDEX cable_links_1 ON cable_links(group_id, connected_at);
CREATE UNIQUE INDEX cable_active_endpoint_id ON cable_links(endpoint_id) WHERE disconnected_at IS NULL;
CREATE UNIQUE INDEX cable_active_port_id ON cable_links(port_id) WHERE disconnected_at IS NULL;

CREATE TABLE cable_receipts (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    caller text NOT NULL,
    command text NOT NULL,
    request_key text NOT NULL,
    digest text NOT NULL,
    result_ref text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX cable_receipts_0 ON cable_receipts(group_id);
CREATE UNIQUE INDEX cable_receipts_1 ON cable_receipts(group_id, caller, command, request_key);
CREATE INDEX cable_receipts_2 ON cable_receipts(expires_at);

CREATE INDEX cable_tips_interface_id ON cable_tips(interface_id);
CREATE INDEX cable_paths_to_id ON cable_paths(to_id);
CREATE INDEX cable_runs_corrects_id ON cable_runs(corrects_id);
CREATE INDEX cable_assertions_endpoint_id ON cable_assertions(endpoint_id);
CREATE INDEX cable_assertions_channel_id ON cable_assertions(channel_id);
CREATE INDEX cable_assertions_supersedes_id ON cable_assertions(supersedes_id);
CREATE INDEX cable_stock_movements_corrects_id ON cable_stock_movements(corrects_id);
CREATE INDEX cable_links_endpoint_id ON cable_links(endpoint_id);
CREATE INDEX cable_links_port_id ON cable_links(port_id);
CREATE INDEX cable_links_configuration_id ON cable_links(configuration_id);
-- +goose Down
DROP TABLE cable_receipts;
DROP TABLE cable_links;
DROP TABLE cable_ports;
DROP TABLE cable_stock_movements;
DROP TABLE cable_values;
DROP TABLE cable_assertions;
DROP TABLE cable_evidences;
DROP TABLE cable_runs;
DROP TABLE cable_converters;
DROP TABLE cable_channels;
DROP TABLE cable_paths;
DROP TABLE cable_tips;
DROP TABLE cable_configurations;
DROP TABLE cable_endpoints;
DROP TABLE cable_profiles;
DROP TABLE cable_mating_rules;
DROP TABLE cable_definitions;
ALTER TABLE exports DROP COLUMN allow_cable_import;
ALTER TABLE exports DROP COLUMN contains_cables;
ALTER TABLE federated_credentials DROP COLUMN cable_scope;
ALTER TABLE api_keys DROP COLUMN cable_scope;
ALTER TABLE user_groups DROP COLUMN cable_read_only;
ALTER TABLE groups DROP COLUMN cables_enabled;
