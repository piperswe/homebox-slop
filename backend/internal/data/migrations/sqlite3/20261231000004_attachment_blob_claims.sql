-- +goose Up
ALTER TABLE attachment_cleanup_jobs ADD COLUMN claim_token uuid;

-- +goose Down
ALTER TABLE attachment_cleanup_jobs DROP COLUMN claim_token;
