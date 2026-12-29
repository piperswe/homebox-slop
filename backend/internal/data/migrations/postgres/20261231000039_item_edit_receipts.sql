-- +goose Up
CREATE TABLE item_edit_receipts (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT item_edit_receipts_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL,
    caller varchar(255) NOT NULL,
    request_key varchar(128) NOT NULL,
    payload_digest varchar(64) NOT NULL,
    result_ref text NOT NULL,
    expires_at timestamptz NOT NULL,
    pending boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX item_edit_scope ON item_edit_receipts (group_id, entity_id, caller, request_key);
CREATE INDEX item_edit_expiry ON item_edit_receipts (pending, expires_at);

-- +goose Down
DROP TABLE item_edit_receipts;
