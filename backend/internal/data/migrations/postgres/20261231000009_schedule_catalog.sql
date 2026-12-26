-- +goose Up
CREATE TABLE catalog_component_observations (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    role_id uuid NOT NULL REFERENCES equipment_roles(id) ON DELETE CASCADE,
    accounted_line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    revision integer NOT NULL CHECK (revision >= 1),
    observed_on varchar(10) NOT NULL,
    make varchar(100) NOT NULL,
    model varchar(160) NOT NULL,
    confidence varchar(16) NOT NULL CHECK (confidence IN ('observed','reported','unknown')),
    evidence varchar(500) NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX catalogcomponentobservation_role_id_revision ON catalog_component_observations(role_id, revision);
CREATE INDEX catalogcomponentobservation_accounted_line_id ON catalog_component_observations(accounted_line_id);

CREATE TABLE schedule_catalog_sources (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    schedule_revision_id uuid NOT NULL UNIQUE REFERENCES schedule_rule_revisions(id) ON DELETE CASCADE,
    observation_id uuid REFERENCES catalog_component_observations(id) ON DELETE RESTRICT,
    snapshot text NOT NULL CHECK (length(snapshot) BETWEEN 1 AND 32768),
    digest varchar(64) NOT NULL CHECK (length(digest) = 64)
);
CREATE INDEX schedulecatalogsource_observation_id ON schedule_catalog_sources(observation_id);

CREATE TABLE catalog_observation_lines (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    observation_id uuid NOT NULL REFERENCES catalog_component_observations(id) ON DELETE CASCADE,
    line_id uuid NOT NULL REFERENCES service_lines(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX catalogobservationline_observation_id_line_id ON catalog_observation_lines(observation_id, line_id);
CREATE INDEX catalogobservationline_line_id ON catalog_observation_lines(line_id);

-- +goose Down
DROP TABLE catalog_observation_lines;
DROP TABLE schedule_catalog_sources;
DROP TABLE catalog_component_observations;
