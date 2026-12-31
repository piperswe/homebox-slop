-- +goose Up
ALTER TABLE inbox_dismissals ADD COLUMN until timestamptz;

-- +goose Down
ALTER TABLE inbox_dismissals DROP COLUMN until;
