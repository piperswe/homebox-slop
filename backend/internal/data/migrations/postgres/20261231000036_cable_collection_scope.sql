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

ALTER TABLE cable_links ADD CONSTRAINT cable_links_endpoint_id_collection_fk
    FOREIGN KEY (group_id, endpoint_id) REFERENCES cable_endpoints(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE cable_links ADD CONSTRAINT cable_links_port_id_collection_fk
    FOREIGN KEY (group_id, port_id) REFERENCES cable_ports(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE cable_links ADD CONSTRAINT cable_links_configuration_id_collection_fk
    FOREIGN KEY (group_id, configuration_id) REFERENCES cable_configurations(group_id, id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE cable_values ADD CONSTRAINT cable_values_assertion_id_collection_fk
    FOREIGN KEY (group_id, assertion_id) REFERENCES cable_assertions(group_id, id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE cable_links DROP CONSTRAINT cable_links_endpoint_id_collection_fk;
ALTER TABLE cable_links DROP CONSTRAINT cable_links_port_id_collection_fk;
ALTER TABLE cable_links DROP CONSTRAINT cable_links_configuration_id_collection_fk;
ALTER TABLE cable_values DROP CONSTRAINT cable_values_assertion_id_collection_fk;
DROP INDEX cable_assertions_collection_id;
DROP INDEX cable_configurations_collection_id;
DROP INDEX cable_ports_collection_id;
DROP INDEX cable_endpoints_collection_id;
