-- +goose Up
-- Abort before changing tables if older data contains inconsistent collection edges.
CREATE TEMP TABLE cable_collection_scope_preflight (
    invalid INTEGER NOT NULL CONSTRAINT cable_existing_edges_require_collection_repair CHECK (invalid = 0)
);
INSERT INTO cable_collection_scope_preflight
SELECT COUNT(*) FROM (
    SELECT 1 FROM cable_links AS c
    WHERE c.endpoint_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM cable_endpoints AS p WHERE p.id = c.endpoint_id AND p.group_id = c.group_id
    )
    UNION ALL
    SELECT 1 FROM cable_links AS c
    WHERE c.port_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM cable_ports AS p WHERE p.id = c.port_id AND p.group_id = c.group_id
    )
    UNION ALL
    SELECT 1 FROM cable_links AS c
    WHERE c.configuration_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM cable_configurations AS p WHERE p.id = c.configuration_id AND p.group_id = c.group_id
    )
    UNION ALL
    SELECT 1 FROM cable_values AS c
    WHERE c.assertion_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM cable_assertions AS p WHERE p.id = c.assertion_id AND p.group_id = c.group_id
    )
) AS invalid_cable_edges;
DROP TABLE cable_collection_scope_preflight;

CREATE UNIQUE INDEX cable_endpoints_collection_id ON cable_endpoints(group_id, id);
CREATE UNIQUE INDEX cable_ports_collection_id ON cable_ports(group_id, id);
CREATE UNIQUE INDEX cable_configurations_collection_id ON cable_configurations(group_id, id);
CREATE UNIQUE INDEX cable_assertions_collection_id ON cable_assertions(group_id, id);

CREATE TABLE cable_links_rebuilt (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    endpoint_id uuid REFERENCES cable_endpoints(id) ON DELETE SET NULL,
    port_id uuid REFERENCES cable_ports(id) ON DELETE SET NULL,
    configuration_id uuid REFERENCES cable_configurations(id) ON DELETE SET NULL,
    connected_at datetime NOT NULL,
    disconnected_at datetime,
    snapshot text NOT NULL,
    revision bigint NOT NULL,
    CHECK (disconnected_at IS NOT NULL OR (endpoint_id IS NOT NULL AND port_id IS NOT NULL)),
    CONSTRAINT cable_links_endpoint_id_collection_fk
        FOREIGN KEY (group_id, endpoint_id) REFERENCES cable_endpoints(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT cable_links_port_id_collection_fk
        FOREIGN KEY (group_id, port_id) REFERENCES cable_ports(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT cable_links_configuration_id_collection_fk
        FOREIGN KEY (group_id, configuration_id) REFERENCES cable_configurations(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED
);
INSERT INTO cable_links_rebuilt (id, created_at, updated_at, group_id, endpoint_id, port_id, configuration_id, connected_at, disconnected_at, snapshot, revision)
SELECT id, created_at, updated_at, group_id, endpoint_id, port_id, configuration_id, connected_at, disconnected_at, snapshot, revision FROM cable_links;
DROP TABLE cable_links;
ALTER TABLE cable_links_rebuilt RENAME TO cable_links;
CREATE INDEX cable_links_0 ON cable_links(group_id);
CREATE INDEX cable_links_1 ON cable_links(group_id, connected_at);
CREATE UNIQUE INDEX cable_active_endpoint_id ON cable_links(endpoint_id) WHERE disconnected_at IS NULL;
CREATE UNIQUE INDEX cable_active_port_id ON cable_links(port_id) WHERE disconnected_at IS NULL;
CREATE INDEX cable_links_endpoint_id ON cable_links(endpoint_id);
CREATE INDEX cable_links_port_id ON cable_links(port_id);
CREATE INDEX cable_links_configuration_id ON cable_links(configuration_id);

CREATE TABLE cable_values_rebuilt (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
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
    CHECK (lower_bound <= upper_bound),
    CONSTRAINT cable_values_assertion_id_collection_fk
        FOREIGN KEY (group_id, assertion_id) REFERENCES cable_assertions(group_id, id) ON DELETE CASCADE
);
INSERT INTO cable_values_rebuilt (id, created_at, updated_at, group_id, assertion_id, member_key, width_px, height_px, refresh_mhz, depth_bits, hdr, chroma, lower_bound, upper_bound, lower_inclusive, upper_inclusive)
SELECT id, created_at, updated_at, group_id, assertion_id, member_key, width_px, height_px, refresh_mhz, depth_bits, hdr, chroma, lower_bound, upper_bound, lower_inclusive, upper_inclusive FROM cable_values;
DROP TABLE cable_values;
ALTER TABLE cable_values_rebuilt RENAME TO cable_values;
CREATE INDEX cable_values_0 ON cable_values(group_id);
CREATE INDEX cable_values_1 ON cable_values(assertion_id);
CREATE INDEX cable_values_2 ON cable_values(width_px, height_px, refresh_mhz);


-- +goose Down
CREATE TABLE cable_links_rebuilt (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    endpoint_id uuid REFERENCES cable_endpoints(id) ON DELETE SET NULL,
    port_id uuid REFERENCES cable_ports(id) ON DELETE SET NULL,
    configuration_id uuid REFERENCES cable_configurations(id) ON DELETE SET NULL,
    connected_at datetime NOT NULL,
    disconnected_at datetime,
    snapshot text NOT NULL,
    revision bigint NOT NULL,
    CHECK (disconnected_at IS NOT NULL OR (endpoint_id IS NOT NULL AND port_id IS NOT NULL))
);
INSERT INTO cable_links_rebuilt (id, created_at, updated_at, group_id, endpoint_id, port_id, configuration_id, connected_at, disconnected_at, snapshot, revision)
SELECT id, created_at, updated_at, group_id, endpoint_id, port_id, configuration_id, connected_at, disconnected_at, snapshot, revision FROM cable_links;
DROP TABLE cable_links;
ALTER TABLE cable_links_rebuilt RENAME TO cable_links;
CREATE INDEX cable_links_0 ON cable_links(group_id);
CREATE INDEX cable_links_1 ON cable_links(group_id, connected_at);
CREATE UNIQUE INDEX cable_active_endpoint_id ON cable_links(endpoint_id) WHERE disconnected_at IS NULL;
CREATE UNIQUE INDEX cable_active_port_id ON cable_links(port_id) WHERE disconnected_at IS NULL;
CREATE INDEX cable_links_endpoint_id ON cable_links(endpoint_id);
CREATE INDEX cable_links_port_id ON cable_links(port_id);
CREATE INDEX cable_links_configuration_id ON cable_links(configuration_id);

CREATE TABLE cable_values_rebuilt (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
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
INSERT INTO cable_values_rebuilt (id, created_at, updated_at, group_id, assertion_id, member_key, width_px, height_px, refresh_mhz, depth_bits, hdr, chroma, lower_bound, upper_bound, lower_inclusive, upper_inclusive)
SELECT id, created_at, updated_at, group_id, assertion_id, member_key, width_px, height_px, refresh_mhz, depth_bits, hdr, chroma, lower_bound, upper_bound, lower_inclusive, upper_inclusive FROM cable_values;
DROP TABLE cable_values;
ALTER TABLE cable_values_rebuilt RENAME TO cable_values;
CREATE INDEX cable_values_0 ON cable_values(group_id);
CREATE INDEX cable_values_1 ON cable_values(assertion_id);
CREATE INDEX cable_values_2 ON cable_values(width_px, height_px, refresh_mhz);

DROP INDEX cable_assertions_collection_id;
DROP INDEX cable_configurations_collection_id;
DROP INDEX cable_ports_collection_id;
DROP INDEX cable_endpoints_collection_id;
