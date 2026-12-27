-- +goose Up
-- Prior ZIP restores wrote UTC RFC3339 strings into SQLite datetime columns.
-- Use the driver's live representation without truncating subsecond precision.
UPDATE maintenance_entries SET scheduled_date = replace(substr(scheduled_date, 1, length(scheduled_date) - 1), 'T', ' ') || '+00:00'
WHERE typeof(scheduled_date) = 'text' AND scheduled_date GLOB '????-??-??T??:??:??*Z';
UPDATE maintenance_entries SET date = replace(substr(date, 1, length(date) - 1), 'T', ' ') || '+00:00'
WHERE typeof(date) = 'text' AND date GLOB '????-??-??T??:??:??*Z';
UPDATE entities SET updated_at = replace(substr(updated_at, 1, length(updated_at) - 1), 'T', ' ') || '+00:00'
WHERE typeof(updated_at) = 'text' AND updated_at GLOB '????-??-??T??:??:??*Z';
UPDATE entities SET created_at = replace(substr(created_at, 1, length(created_at) - 1), 'T', ' ') || '+00:00'
WHERE typeof(created_at) = 'text' AND created_at GLOB '????-??-??T??:??:??*Z';

-- +goose Down
-- Both representations encode the same instant; no reversal is required.
SELECT 1;
