-- +goose Up
UPDATE attachments SET mime_type = 'application/octet-stream' WHERE mime_type IS NULL;
ALTER TABLE attachments ALTER COLUMN mime_type SET NOT NULL;
CREATE INDEX IF NOT EXISTS idx_attachments_entity_id ON attachments(entity_attachments);
CREATE INDEX IF NOT EXISTS idx_attachments_path ON attachments(path);
CREATE INDEX IF NOT EXISTS idx_attachments_type ON attachments(type);
CREATE INDEX IF NOT EXISTS idx_attachments_thumbnail ON attachments(attachment_thumbnail);
