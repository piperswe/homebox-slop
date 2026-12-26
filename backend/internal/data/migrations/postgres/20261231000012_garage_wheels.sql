-- +goose Up
CREATE TABLE garage_wheel_items (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    item_id uuid NOT NULL UNIQUE REFERENCES entities(id) ON DELETE RESTRICT,
    kind varchar(16) NOT NULL CHECK (kind IN ('tire_set', 'wheel', 'tire', 'inner_tube')),
    layout varchar(16) NOT NULL DEFAULT '',
    coverage varchar(80) NOT NULL DEFAULT '',
    size varchar(80) NOT NULL DEFAULT '',
    rear_size varchar(80) NOT NULL DEFAULT '',
    construction varchar(16) NOT NULL DEFAULT '' CHECK (construction IN ('', 'radial', 'bias', 'bias_belted', 'other')),
    load_rating varchar(80) NOT NULL DEFAULT '',
    speed_rating varchar(80) NOT NULL DEFAULT '',
    manufacture_code varchar(80) NOT NULL DEFAULT '',
    manufactured_on varchar(10) NOT NULL DEFAULT '',
    direction varchar(16) NOT NULL DEFAULT '' CHECK (direction IN ('', 'directional', 'non_directional')),
    break_in_distance varchar(20) NOT NULL DEFAULT '',
    break_in_unit varchar(16) NOT NULL DEFAULT '',
    warranty_distance varchar(20) NOT NULL DEFAULT '',
    warranty_unit varchar(16) NOT NULL DEFAULT '',
    warranty_months integer NOT NULL DEFAULT 0 CHECK (warranty_months BETWEEN 0 AND 1200),
    warranty_notes varchar(1000) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK ((kind = 'tire_set' AND layout <> '' AND coverage <> '') OR
           (kind <> 'tire_set' AND layout = '' AND coverage = '' AND rear_size = '')),
    CHECK ((break_in_distance = '' AND break_in_unit = '') OR (break_in_distance <> '' AND break_in_unit IN ('mi', 'km'))),
    CHECK ((warranty_distance = '' AND warranty_unit = '') OR (warranty_distance <> '' AND warranty_unit IN ('mi', 'km')))
);

CREATE TABLE garage_wheel_measurements (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    item_id uuid NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    tire_id uuid REFERENCES entities(id) ON DELETE RESTRICT,
    role_id uuid REFERENCES equipment_roles(id) ON DELETE RESTRICT,
    line_id uuid REFERENCES service_lines(id) ON DELETE SET NULL,
    kind varchar(16) NOT NULL CHECK (kind IN ('pressure', 'tread_depth')),
    observed_date varchar(10) NOT NULL,
    observed_time varchar(5) NOT NULL DEFAULT '',
    observed_order integer NOT NULL CHECK (observed_order BETWEEN 1 AND 1000000),
    raw_value varchar(20) NOT NULL,
    raw_unit varchar(16) NOT NULL,
    basis varchar(16) NOT NULL DEFAULT '',
    location varchar(16) NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK (tire_id IS NULL OR (tire_id <> item_id AND role_id IS NOT NULL)),
    CHECK ((kind = 'pressure' AND basis IN ('cold', 'hot', 'unknown') AND location = '') OR (kind = 'tread_depth' AND basis = ''))
);
CREATE INDEX garagewheelmeasurement_group_item_point ON garage_wheel_measurements(group_id, item_id, observed_date, observed_order, id);
CREATE INDEX garagewheelmeasurement_group_tire_point ON garage_wheel_measurements(group_id, tire_id, observed_date, observed_order, id);
CREATE INDEX garagewheelmeasurement_line_id ON garage_wheel_measurements(line_id);

ALTER TABLE schedule_decisions ADD COLUMN wheel_measurement_id uuid REFERENCES garage_wheel_measurements(id) ON DELETE CASCADE
    CHECK (wheel_measurement_id IS NULL OR (phase = 'condition' AND condition_report_id IS NULL AND context_id IS NULL));
CREATE INDEX scheduledecision_wheel_measurement_id ON schedule_decisions(wheel_measurement_id);

ALTER TABLE service_appointment_targets ADD COLUMN wheel_measurement_id uuid REFERENCES garage_wheel_measurements(id) ON DELETE SET NULL
    CHECK (wheel_measurement_id IS NULL OR (phase = 'condition' AND condition_report_id IS NULL AND context_id IS NULL));
CREATE INDEX serviceappointmenttarget_wheel_measurement_id ON service_appointment_targets(wheel_measurement_id);

ALTER TABLE garage_deadlines ADD COLUMN wheel_measurement_id uuid REFERENCES garage_wheel_measurements(id) ON DELETE CASCADE
    CHECK (wheel_measurement_id IS NULL OR (schedule_revision_id IS NOT NULL AND phase = 'condition'
           AND condition_report_id IS NULL AND context_id IS NULL));
CREATE INDEX garagedeadline_wheel_measurement_id ON garage_deadlines(wheel_measurement_id);

-- +goose Down
DROP INDEX garagedeadline_wheel_measurement_id;
ALTER TABLE garage_deadlines DROP COLUMN wheel_measurement_id;
DROP INDEX serviceappointmenttarget_wheel_measurement_id;
ALTER TABLE service_appointment_targets DROP COLUMN wheel_measurement_id;
DROP INDEX scheduledecision_wheel_measurement_id;
ALTER TABLE schedule_decisions DROP COLUMN wheel_measurement_id;
DROP TABLE garage_wheel_measurements;
DROP TABLE garage_wheel_items;
