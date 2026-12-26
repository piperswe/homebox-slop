-- +goose Up
CREATE TABLE garage_energy_events (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    expense_id uuid REFERENCES garage_expenses(id) ON DELETE RESTRICT,
    reading_id uuid REFERENCES usage_readings(id) ON DELETE RESTRICT,
    stream varchar(16) NOT NULL CHECK (stream IN ('fuel', 'charging')),
    occurred_at timestamptz NOT NULL,
    local_date varchar(10) NOT NULL CHECK (length(local_date) = 10),
    local_time varchar(5) NOT NULL CHECK (length(local_time) = 5),
    energy_type varchar(32) NOT NULL,
    quantity varchar(20) NOT NULL,
    unit varchar(16) NOT NULL,
    basis varchar(16) NOT NULL,
    is_full boolean NOT NULL DEFAULT false,
    end_charge integer CHECK (end_charge BETWEEN 1 AND 100),
    gap_before boolean NOT NULL DEFAULT false,
    removed boolean NOT NULL DEFAULT false,
    station varchar(160) NOT NULL DEFAULT '' CHECK (length(station) <= 160),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CONSTRAINT energy_event_expense CHECK (
        (removed AND expense_id IS NULL AND reading_id IS NULL AND
         station = '' AND energy_type = '' AND quantity = '' AND unit = '' AND basis = '' AND
         NOT is_full AND end_charge IS NULL AND NOT gap_before) OR
        (NOT removed AND expense_id IS NOT NULL AND energy_type <> '' AND quantity <> '' AND unit <> '' AND basis <> '')
    )
);
CREATE UNIQUE INDEX garageenergyevent_expense_id ON garage_energy_events(expense_id);
CREATE INDEX garageenergyevent_reading_id ON garage_energy_events(reading_id);
CREATE UNIQUE INDEX garageenergyevent_entity_id_stream_occurred_at
    ON garage_energy_events(entity_id, stream, occurred_at) WHERE NOT removed;
CREATE INDEX garageenergyevent_active_timeline ON garage_energy_events(entity_id, occurred_at, id) WHERE NOT removed;
CREATE INDEX garageenergyevent_stream_timeline ON garage_energy_events(entity_id, stream, occurred_at);
CREATE INDEX garageenergyevent_stream_resets ON garage_energy_events(entity_id, stream, occurred_at)
    WHERE removed OR gap_before OR is_full;
CREATE INDEX garageenergyevent_entity_id_local_date ON garage_energy_events(entity_id, local_date);

-- +goose Down
DROP TABLE garage_energy_events;
