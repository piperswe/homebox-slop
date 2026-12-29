-- +goose Up
-- Policy-bound keys cannot be reused for an owner-defined destination.
DELETE FROM ai_secrets;
ALTER TABLE ai_secrets RENAME COLUMN ciphertext TO credential;
UPDATE ai_index_jobs SET status='cancelled', lease='', lease_until=0
 WHERE status IN ('queued','running','paused','failed');
UPDATE ai_settings SET pending_revision=0, previous_revision=0, previous_until=0;

-- +goose Down
DELETE FROM ai_secrets;
ALTER TABLE ai_secrets RENAME COLUMN credential TO ciphertext;
