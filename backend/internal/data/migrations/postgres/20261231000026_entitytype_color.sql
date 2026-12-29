-- +goose Up
ALTER TABLE entity_types ADD COLUMN IF NOT EXISTS color varchar(255) NULL;

-- +goose Down
ALTER TABLE entity_types DROP COLUMN color;