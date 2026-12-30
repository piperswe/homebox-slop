-- +goose Up
ALTER TABLE inbox_dismissals ADD COLUMN until datetime;

-- +goose Down
ALTER TABLE inbox_dismissals DROP COLUMN until;
