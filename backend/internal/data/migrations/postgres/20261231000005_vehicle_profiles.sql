-- +goose Up
CREATE TABLE vehicle_profiles (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL UNIQUE REFERENCES entities(id) ON DELETE CASCADE,
    kind varchar(64) NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    definition_version integer NOT NULL CHECK (definition_version > 0),
    revision integer NOT NULL CHECK (revision > 0),
    model_year integer CHECK (model_year BETWEEN 1800 AND 2200),
    market varchar(64) NOT NULL DEFAULT '',
    generation varchar(64) NOT NULL DEFAULT '',
    trim varchar(64) NOT NULL DEFAULT '',
    powertrain varchar(64) NOT NULL DEFAULT '',
    drivetrain varchar(64) NOT NULL DEFAULT '',
    paint_code varchar(64) NOT NULL DEFAULT '',
    vin varchar(255) NOT NULL DEFAULT '',
    frame_number varchar(255) NOT NULL DEFAULT '',
    identifier_format varchar(32) NOT NULL,
    wheel_layout varchar(32) NOT NULL,
    propulsion varchar(32) NOT NULL,
    final_drive varchar(32) NOT NULL,
    suspension varchar(32) NOT NULL,
    battery varchar(32) NOT NULL,
    registration boolean NOT NULL,
    distance_unit varchar(32) NOT NULL,
    riding_hours boolean NOT NULL
);
CREATE INDEX vehicleprofile_vin ON vehicle_profiles(vin);

-- +goose Down
DROP TABLE vehicle_profiles;
