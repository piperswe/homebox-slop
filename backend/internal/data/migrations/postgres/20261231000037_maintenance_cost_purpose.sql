-- +goose Up
ALTER TABLE maintenance_entries ADD COLUMN estimated_cost double precision NULL;
ALTER TABLE maintenance_entries ADD COLUMN actual_cost double precision NULL;
ALTER TABLE maintenance_entries ADD COLUMN legacy_cost_status varchar(255) NOT NULL DEFAULT 'unclassified';

UPDATE maintenance_entries
SET legacy_cost_status = 'historical'
WHERE cost <> 0 AND CAST(date AT TIME ZONE 'UTC' AS date) BETWEEN '0100-01-01' AND CAST(CURRENT_TIMESTAMP AT TIME ZONE 'UTC' AS date);

-- +goose Down
ALTER TABLE maintenance_entries DROP COLUMN legacy_cost_status;
ALTER TABLE maintenance_entries DROP COLUMN actual_cost;
ALTER TABLE maintenance_entries DROP COLUMN estimated_cost;
