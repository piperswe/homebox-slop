-- +goose Up
CREATE TABLE garage_components (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    part_id uuid NOT NULL UNIQUE REFERENCES entities(id) ON DELETE RESTRICT,
    original_host_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    designated_host_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    kind varchar(16) NOT NULL DEFAULT 'part' CHECK (kind IN ('part', 'accessory', 'key')),
    origin varchar(16) NOT NULL DEFAULT 'unknown' CHECK (origin IN ('unknown', 'factory', 'replacement')),
    confidence varchar(16) NOT NULL DEFAULT 'unknown' CHECK (confidence IN ('unknown', 'reported', 'confirmed')),
    source varchar(1000) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK (original_host_id IS NULL OR (original_host_id <> part_id AND origin = 'factory')),
    CHECK (designated_host_id IS NULL OR designated_host_id <> part_id)
);
CREATE INDEX garagecomponent_original_host_id_part_id ON garage_components(original_host_id, part_id);
CREATE INDEX garagecomponent_designated_host_id_part_id ON garage_components(designated_host_id, part_id);

CREATE TABLE garage_component_prior_usages (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    component_id uuid NOT NULL REFERENCES garage_components(id) ON DELETE CASCADE,
    measure varchar(80) NOT NULL,
    dimension varchar(16) NOT NULL CHECK (dimension IN ('distance', 'duration', 'cycles', 'volume')),
    raw_value varchar(20) NOT NULL,
    raw_unit varchar(16) NOT NULL,
    complete boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX garagecomponentpriorusage_component_id_measure ON garage_component_prior_usages(component_id, measure);

CREATE TABLE garage_compatibility_evidences (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    part_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    role_id uuid NOT NULL REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    adapter_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    state varchar(16) NOT NULL CHECK (state IN ('unknown', 'compatible', 'incompatible', 'conditional')),
    source varchar(16) NOT NULL CHECK (source IN ('owner', 'published')),
    reference varchar(1000) NOT NULL DEFAULT '',
    constraints varchar(1000) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE INDEX garagecompatibilityevidence_group_id_part_id_role_id_id ON garage_compatibility_evidences(group_id, part_id, role_id, id);

CREATE TABLE garage_installations (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    part_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    host_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    CHECK (part_id <> host_id)
);
CREATE INDEX garageinstallation_group_id_part_id_id ON garage_installations(group_id, part_id, id);
CREATE INDEX garageinstallation_group_id_host_id_id ON garage_installations(group_id, host_id, id);

CREATE TABLE garage_installation_actions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    undo_of_id uuid UNIQUE REFERENCES garage_installation_actions(id),
    kind varchar(24) NOT NULL CHECK (kind IN ('change', 'undo')),
    actor_label varchar(255) NOT NULL,
    reason varchar(1000) NOT NULL DEFAULT '',
    CHECK (undo_of_id IS NULL OR kind = 'undo'),
    CHECK (undo_of_id IS NULL OR undo_of_id <> id)
);
CREATE INDEX garageinstallationaction_group_id_id ON garage_installation_actions(group_id, id);

CREATE TABLE garage_installation_revisions (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    installation_id uuid NOT NULL REFERENCES garage_installations(id) ON DELETE CASCADE,
    action_id uuid NOT NULL REFERENCES garage_installation_actions(id) ON DELETE CASCADE,
    role_id uuid REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    adapter_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    start_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    end_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    start_date varchar(10) NOT NULL,
    start_time varchar(5) NOT NULL DEFAULT '',
    start_order integer NOT NULL CHECK (start_order BETWEEN 1 AND 1000000),
    end_date varchar(10) NOT NULL DEFAULT '',
    end_time varchar(5) NOT NULL DEFAULT '',
    end_order integer NOT NULL DEFAULT 0,
    observed boolean NOT NULL DEFAULT false,
    voided boolean NOT NULL DEFAULT false,
    "current" boolean NOT NULL DEFAULT true,
    revision integer NOT NULL CHECK (revision > 0),
    CHECK ((end_date = '' AND end_order = 0 AND end_time = '' AND end_line_id IS NULL) OR
           (end_order BETWEEN 1 AND 1000000 AND (end_date > start_date OR (end_date = start_date AND end_order > start_order))))
);
CREATE UNIQUE INDEX garageinstallationrevision_installation_id_revision ON garage_installation_revisions(installation_id, revision);
CREATE UNIQUE INDEX garageinstallationrevision_installation_id ON garage_installation_revisions(installation_id) WHERE "current";
CREATE UNIQUE INDEX garageinstallationrevision_action_id_installation_id ON garage_installation_revisions(action_id, installation_id);
CREATE INDEX garageinstallationrevision_role_id_current_end_date ON garage_installation_revisions(role_id, "current", end_date);
CREATE INDEX garageinstallationrevision_start_line_id_current ON garage_installation_revisions(start_line_id, "current");
CREATE INDEX garageinstallationrevision_end_line_id_current ON garage_installation_revisions(end_line_id, "current");

CREATE TABLE garage_installation_readings (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    revision_id uuid NOT NULL REFERENCES garage_installation_revisions(id) ON DELETE CASCADE,
    meter_id uuid NOT NULL REFERENCES usage_meters(id) ON DELETE RESTRICT,
    reading_id uuid NOT NULL REFERENCES usage_readings(id) ON DELETE RESTRICT,
    boundary varchar(5) NOT NULL CHECK (boundary IN ('start', 'end'))
);
CREATE UNIQUE INDEX garageinstallationreading_revision_id_boundary_meter_id ON garage_installation_readings(revision_id, boundary, meter_id);
CREATE INDEX garageinstallationreading_reading_id_revision_id ON garage_installation_readings(reading_id, revision_id);

CREATE TABLE garage_stock_movements (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    item_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    source_line_id uuid NOT NULL,
    reversal_of_id uuid UNIQUE REFERENCES garage_stock_movements(id),
    purchase_item_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    delta bigint NOT NULL CHECK (delta BETWEEN -999999999999999999 AND 999999999999999999),
    CHECK ((delta < 0 AND reversal_of_id IS NULL) OR (delta > 0 AND (reversal_of_id IS NULL OR reversal_of_id <> id))),
    CHECK (line_id IS NULL OR line_id = source_line_id)
);
CREATE INDEX garagestockmovement_group_id_source_line_id_item_id ON garage_stock_movements(group_id, source_line_id, item_id);
CREATE INDEX garagestockmovement_group_id_item_id_id ON garage_stock_movements(group_id, item_id, id);

CREATE TABLE garage_service_components (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    line_id uuid NOT NULL UNIQUE REFERENCES service_lines(id) ON DELETE CASCADE,
    part_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    installation_id uuid REFERENCES garage_installations(id) ON DELETE RESTRICT
);
CREATE INDEX garageservicecomponent_group_id_part_id_line_id ON garage_service_components(group_id, part_id, line_id);
CREATE INDEX garageservicecomponent_installation_id_line_id ON garage_service_components(installation_id, line_id);

-- +goose Down
DROP TABLE garage_service_components;
DROP TABLE garage_stock_movements;
DROP TABLE garage_installation_readings;
DROP TABLE garage_installation_revisions;
DROP TABLE garage_installation_actions;
DROP TABLE garage_installations;
DROP TABLE garage_compatibility_evidences;
DROP TABLE garage_component_prior_usages;
DROP TABLE garage_components;
