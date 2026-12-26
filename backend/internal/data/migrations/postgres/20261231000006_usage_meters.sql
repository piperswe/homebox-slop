-- +goose Up
CREATE TABLE usage_meters (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    dimension varchar(16) NOT NULL CHECK (dimension IN ('distance','duration','cycles','volume')),
    mode varchar(16) NOT NULL CHECK (mode IN ('counter','trips')),
    display_unit varchar(16) NOT NULL,
    is_primary boolean NOT NULL DEFAULT false CHECK (NOT is_primary OR (dimension = 'distance' AND mode = 'counter')),
    prior_known boolean NOT NULL DEFAULT false CHECK (NOT prior_known OR mode = 'counter'),
    annual_override varchar(80),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE INDEX usagemeter_entity_id_id ON usage_meters(entity_id, id);
CREATE UNIQUE INDEX usagemeter_entity_id ON usage_meters(entity_id) WHERE is_primary;

CREATE TABLE meter_segments (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    meter_id uuid NOT NULL REFERENCES usage_meters(id) ON DELETE CASCADE,
    kind varchar(16) NOT NULL CHECK (kind IN ('initial','replacement','rollover')),
    unit varchar(16) NOT NULL DEFAULT '',
    capacity varchar(20) NOT NULL DEFAULT '',
    prior_final varchar(20) NOT NULL DEFAULT '',
    new_start varchar(20) NOT NULL DEFAULT ''
);
CREATE INDEX metersegment_meter_id_kind ON meter_segments(meter_id, kind);
CREATE UNIQUE INDEX metersegment_meter_id ON meter_segments(meter_id) WHERE kind = 'initial';

CREATE TABLE usage_readings (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    meter_id uuid NOT NULL REFERENCES usage_meters(id) ON DELETE CASCADE,
    segment_id uuid NOT NULL REFERENCES meter_segments(id) ON DELETE CASCADE,
    opens_segment boolean NOT NULL DEFAULT false,
    observed_date varchar(10) NOT NULL,
    observed_time varchar(5) NOT NULL DEFAULT '',
    day_order integer NOT NULL CHECK (day_order BETWEEN 1 AND 1000000),
    trip_start_date varchar(10) NOT NULL DEFAULT '',
    trip_start_time varchar(5) NOT NULL DEFAULT '',
    trip_start_order integer NOT NULL DEFAULT 0 CHECK (trip_start_order BETWEEN 0 AND 1000000),
    raw_value varchar(20) NOT NULL,
    raw_unit varchar(16) NOT NULL,
    normalized_value varchar(80) NOT NULL,
    source varchar(100) NOT NULL CHECK (length(source) BETWEEN 1 AND 100),
    source_key varchar(255),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
CREATE UNIQUE INDEX usagereading_meter_id_observed_date_day_order ON usage_readings(meter_id, observed_date, day_order);
CREATE UNIQUE INDEX usagereading_meter_id_source_source_key ON usage_readings(meter_id, source, source_key);
CREATE INDEX usagereading_segment_id ON usage_readings(segment_id);
CREATE UNIQUE INDEX usagereading_segment_opening ON usage_readings(segment_id) WHERE opens_segment;

CREATE TABLE usage_correction_links (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    reading_id uuid NOT NULL REFERENCES usage_readings(id) ON DELETE CASCADE,
    correction_id uuid NOT NULL UNIQUE REFERENCES garage_corrections(id) ON DELETE CASCADE
);
CREATE INDEX usagecorrectionlink_reading_id_created_at_id ON usage_correction_links(reading_id, created_at, id);

-- +goose Down
DROP TABLE usage_correction_links;
DROP TABLE usage_readings;
DROP TABLE meter_segments;
DROP TABLE usage_meters;
