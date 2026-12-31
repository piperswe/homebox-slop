-- +goose Up
CREATE TABLE receipts (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    uploaded_by uuid,
    sha256 varchar(64) NOT NULL,
    filename varchar(255) NOT NULL,
    mime_type varchar(128) NOT NULL,
    size bigint NOT NULL,
    storage_path varchar(512) NOT NULL,
    state varchar(12) NOT NULL DEFAULT 'uploaded',
    kind varchar(24) NOT NULL DEFAULT 'unknown',
    merchant varchar(255) NOT NULL DEFAULT '',
    order_number varchar(128) NOT NULL DEFAULT '',
    order_date varchar(10) NOT NULL DEFAULT '',
    currency varchar(3) NOT NULL DEFAULT '',
    currency_exponent bigint NOT NULL DEFAULT 0,
    subtotal bigint,
    discount bigint,
    tax bigint,
    shipping bigint,
    total bigint,
    notes text NOT NULL DEFAULT '',
    parse_error text NOT NULL DEFAULT '',
    attempts bigint NOT NULL DEFAULT 0,
    claim_token uuid,
    lease_until timestamptz,
    parsed_at timestamptz
);
CREATE UNIQUE INDEX receipts_group_id_sha256 ON receipts (group_id, sha256);
CREATE INDEX receipts_group_id_order_date ON receipts (group_id, order_date);
CREATE INDEX receipts_state_lease_until ON receipts (state, lease_until);
CREATE INDEX receipts_storage_path ON receipts (storage_path);

CREATE TABLE receipt_lines (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    receipt_id uuid NOT NULL REFERENCES "receipts"(id) ON DELETE CASCADE,
    position bigint NOT NULL,
    description text NOT NULL,
    sku varchar(128) NOT NULL DEFAULT '',
    quantity double precision NOT NULL DEFAULT 1,
    unit_price bigint,
    discount bigint,
    line_total bigint,
    allocated_discount bigint NOT NULL DEFAULT 0,
    page bigint NOT NULL,
    vector bytea,
    vector_model varchar(128) NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX receipt_lines_receipt_id_position ON receipt_lines (receipt_id, position);

CREATE TABLE receipt_claims (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    line_id uuid NOT NULL REFERENCES "receipt_lines"(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES "entities"(id) ON DELETE CASCADE,
    quantity double precision NOT NULL,
    amount_minor bigint NOT NULL,
    extra bigint NOT NULL,
    run_id uuid
);
CREATE UNIQUE INDEX receipt_claims_entity_id ON receipt_claims (entity_id);
CREATE INDEX receipt_claims_line_id ON receipt_claims (line_id);

CREATE TABLE receipt_attachments (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    receipt_id uuid NOT NULL REFERENCES "receipts"(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES "attachments"(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX receipt_attachments_receipt_id_attachment_id ON receipt_attachments (receipt_id, attachment_id);
CREATE INDEX receipt_attachments_attachment_id ON receipt_attachments (attachment_id);

CREATE TABLE receipt_directory_revisions (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL REFERENCES "groups"(id) ON DELETE CASCADE,
    revision bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX receipt_directory_revisions_group_id ON receipt_directory_revisions (group_id);

-- +goose Down
DROP TABLE receipt_directory_revisions;
DROP TABLE receipt_attachments;
DROP TABLE receipt_claims;
DROP TABLE receipt_lines;
DROP TABLE receipts;
