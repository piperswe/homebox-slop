-- +goose Up
CREATE TABLE attachment_categories (
    id uuid NOT NULL PRIMARY KEY, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT attachment_categories_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    name varchar(100) NOT NULL, name_key varchar(400) NOT NULL, catalog_group varchar(32) NOT NULL,
    archived boolean NOT NULL DEFAULT false, revision integer NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX attachment_category_group_name ON attachment_categories (group_id, name_key);

ALTER TABLE attachments ADD COLUMN filename text;
ALTER TABLE attachments ADD COLUMN legacy_filename text;
ALTER TABLE attachments ADD COLUMN title_is_default boolean NOT NULL DEFAULT false;
ALTER TABLE attachments ADD COLUMN sha256 varchar(64);
ALTER TABLE attachments ADD COLUMN size bigint;
ALTER TABLE attachments ADD COLUMN revision integer NOT NULL DEFAULT 1;
ALTER TABLE attachments ADD COLUMN description varchar(4000) NOT NULL DEFAULT '';
ALTER TABLE attachments ADD COLUMN document_date varchar(10) NOT NULL DEFAULT '';
ALTER TABLE attachments ADD COLUMN date_kind varchar(16) NOT NULL DEFAULT '';
ALTER TABLE attachments ADD COLUMN version varchar(128) NOT NULL DEFAULT '';
ALTER TABLE attachments ADD COLUMN metadata_version integer NOT NULL DEFAULT 1;
ALTER TABLE attachments ADD COLUMN metadata text NOT NULL DEFAULT '{}';
ALTER TABLE attachments ADD COLUMN custom_category_id uuid
    CONSTRAINT attachments_attachment_categories_custom_category REFERENCES attachment_categories(id);
UPDATE attachments SET legacy_filename = title
WHERE trim(title) <> '' AND type <> 'thumbnail' AND lower(trim(mime_type)) NOT LIKE 'link/url%';
CREATE INDEX attachment_entity_digest ON attachments (sha256, entity_attachments);
CREATE INDEX attachment_category_lookup ON attachments (custom_category_id);
CREATE INDEX attachment_entity_type ON attachments (type, entity_attachments);

CREATE TABLE attachment_preferences (
    id uuid NOT NULL PRIMARY KEY, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT attachment_preferences_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    user_id uuid NOT NULL CONSTRAINT attachment_preferences_users_user REFERENCES users(id) ON DELETE CASCADE,
    revision integer NOT NULL DEFAULT 1, favorites text NOT NULL DEFAULT '[]', hidden text NOT NULL DEFAULT '[]'
);
CREATE UNIQUE INDEX attachment_preference_member ON attachment_preferences (group_id, user_id);

CREATE TABLE attachment_targets (
    id uuid NOT NULL PRIMARY KEY, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    attachment_id uuid NOT NULL CONSTRAINT attachment_targets_attachments_attachment REFERENCES attachments(id) ON DELETE CASCADE,
    target_key varchar(64) NOT NULL, platform varchar(32) NOT NULL DEFAULT '', os varchar(32) NOT NULL DEFAULT '',
    architecture varchar(32) NOT NULL DEFAULT '', os_version varchar(128) NOT NULL DEFAULT '', detail text NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX attachment_target_distinct ON attachment_targets (attachment_id, target_key);
CREATE INDEX attachment_target_filter ON attachment_targets (platform, os, architecture, os_version, attachment_id);

CREATE TABLE attachment_upload_receipts (
    id uuid NOT NULL PRIMARY KEY, created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT attachment_upload_receipts_groups_group REFERENCES "groups"(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL, principal varchar(255) NOT NULL, operation varchar(32) NOT NULL,
    request_key varchar(255) NOT NULL, payload_digest varchar(64) NOT NULL, result_id uuid NOT NULL,
    deduplicated boolean NOT NULL, differences jsonb, original_filename_unknown boolean NOT NULL DEFAULT false, expires_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX attachment_upload_request ON attachment_upload_receipts (group_id, entity_id, principal, operation, request_key);
CREATE INDEX attachment_upload_expiry ON attachment_upload_receipts (expires_at);

-- +goose Down
DROP TABLE attachment_upload_receipts;
DROP TABLE attachment_targets;
DROP TABLE attachment_preferences;
DROP INDEX attachment_entity_type;
DROP INDEX attachment_category_lookup;
DROP INDEX attachment_entity_digest;
ALTER TABLE attachments DROP COLUMN custom_category_id;
ALTER TABLE attachments DROP COLUMN metadata;
ALTER TABLE attachments DROP COLUMN metadata_version;
ALTER TABLE attachments DROP COLUMN version;
ALTER TABLE attachments DROP COLUMN date_kind;
ALTER TABLE attachments DROP COLUMN document_date;
ALTER TABLE attachments DROP COLUMN description;
ALTER TABLE attachments DROP COLUMN revision;
ALTER TABLE attachments DROP COLUMN size;
ALTER TABLE attachments DROP COLUMN sha256;
ALTER TABLE attachments DROP COLUMN title_is_default;
ALTER TABLE attachments DROP COLUMN legacy_filename;
ALTER TABLE attachments DROP COLUMN filename;
DROP TABLE attachment_categories;
