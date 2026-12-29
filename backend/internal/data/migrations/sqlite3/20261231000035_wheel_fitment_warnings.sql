-- +goose Up
ALTER TABLE garage_installation_actions ADD COLUMN wheel_warnings TEXT;

-- +goose Down
ALTER TABLE garage_installation_actions DROP COLUMN wheel_warnings;
