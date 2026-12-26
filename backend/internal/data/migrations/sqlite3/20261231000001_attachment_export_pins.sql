-- +goose Up
CREATE TABLE attachment_export_pins (
    id uuid NOT NULL PRIMARY KEY,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    group_id uuid NOT NULL,
    expires_at datetime NOT NULL
);
CREATE INDEX attachmentexportpin_group_id_expires_at ON attachment_export_pins(group_id, expires_at);
CREATE INDEX attachmentexportpin_expires_at ON attachment_export_pins(expires_at);

-- +goose Down
DROP TABLE attachment_export_pins;
