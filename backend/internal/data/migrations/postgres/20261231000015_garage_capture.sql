-- +goose Up
CREATE TABLE capture_drafts (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE CASCADE,
    document_id uuid REFERENCES garage_documents(id) ON DELETE CASCADE,
    digest varchar(64) NOT NULL,
    provider varchar(50) NOT NULL DEFAULT '',
    model varchar(100) NOT NULL DEFAULT '',
    task varchar(20) NOT NULL,
    payload text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CHECK (task IN ('invoice', 'odometer', 'csv')),
    CHECK (length(payload) <= 200000)
);
CREATE INDEX capturedraft_group_id_entity_id_expires_at ON capture_drafts(group_id, entity_id, expires_at);
CREATE INDEX capturedraft_expires_at ON capture_drafts(expires_at);
CREATE INDEX capturedraft_document_id ON capture_drafts(document_id);

CREATE TABLE capture_sources (
    id uuid PRIMARY KEY NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid REFERENCES attachments(id) ON DELETE SET NULL,
    document_id uuid REFERENCES garage_documents(id) ON DELETE SET NULL,
    usage_reading_id uuid REFERENCES usage_readings(id) ON DELETE CASCADE,
    service_visit_id uuid REFERENCES service_visits(id) ON DELETE CASCADE,
    historical_event_id uuid REFERENCES historical_events(id) ON DELETE CASCADE,
    digest varchar(64) NOT NULL,
    source_key varchar(64) NOT NULL,
    task varchar(20) NOT NULL,
    provider varchar(50) NOT NULL DEFAULT '',
    model varchar(100) NOT NULL DEFAULT '',
    source_location varchar(40) NOT NULL,
    CHECK (task IN ('invoice', 'odometer', 'csv')),
    CONSTRAINT capture_source_one_target CHECK (
        (CASE WHEN usage_reading_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN service_visit_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END) = 1
    )
);
CREATE UNIQUE INDEX capturesource_group_id_entity_id_source_key ON capture_sources(group_id, entity_id, source_key);
CREATE INDEX capturesource_group_id_digest ON capture_sources(group_id, digest);
CREATE INDEX capturesource_attachment_id ON capture_sources(attachment_id);
CREATE INDEX capturesource_document_id ON capture_sources(document_id);
CREATE UNIQUE INDEX capturesource_usage_reading_id ON capture_sources(usage_reading_id);
CREATE UNIQUE INDEX capturesource_service_visit_id ON capture_sources(service_visit_id);
CREATE UNIQUE INDEX capturesource_historical_event_id ON capture_sources(historical_event_id);

-- +goose Down
DROP TABLE capture_sources;
DROP TABLE capture_drafts;
