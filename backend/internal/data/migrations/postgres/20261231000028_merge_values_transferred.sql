-- +goose Up
ALTER TABLE entities ADD COLUMN merge_values_transferred BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE entities DROP COLUMN merge_values_transferred;
