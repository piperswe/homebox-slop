-- +goose Up
ALTER TABLE entities ADD COLUMN garage_disposition_kind varchar(7) NOT NULL DEFAULT ''
    CHECK (garage_disposition_kind IN ('', 'sale', 'gift', 'other', 'unknown'));
ALTER TABLE entities ADD COLUMN garage_disposition_precision varchar(7) NOT NULL DEFAULT ''
    CHECK (garage_disposition_precision IN ('', 'day', 'month', 'year', 'unknown'));
ALTER TABLE entities ADD COLUMN garage_disposition_date varchar(10) NOT NULL DEFAULT ''
    CHECK ((garage_disposition_precision IN ('', 'unknown') AND garage_disposition_date = '') OR
           (substr(garage_disposition_date, 1, 4) BETWEEN '0100' AND '9999' AND
            length(garage_disposition_date) = CASE garage_disposition_precision WHEN 'day' THEN 10 WHEN 'month' THEN 7 WHEN 'year' THEN 4 END));
ALTER TABLE entities ADD COLUMN garage_disposition_notes text NOT NULL DEFAULT ''
    CHECK (length(garage_disposition_notes) <= 1000 AND (
        (garage_disposition_kind = '' AND garage_disposition_precision = '' AND garage_disposition_notes = '') OR
        (garage_disposition_kind <> '' AND garage_disposition_precision <> '' AND (
            (garage_disposition_kind = 'sale' AND garage_disposition_precision = 'day' AND sold_date IS NOT NULL) OR
            ((garage_disposition_kind <> 'sale' OR garage_disposition_precision <> 'day') AND sold_date IS NULL)
        ))
    ));

ALTER TABLE capture_sources RENAME TO old_capture_sources;
CREATE TABLE capture_sources (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    group_id uuid NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    entity_id uuid NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    attachment_id uuid REFERENCES attachments(id) ON DELETE SET NULL,
    document_id uuid REFERENCES garage_documents(id) ON DELETE SET NULL,
    usage_reading_id uuid REFERENCES usage_readings(id) ON DELETE CASCADE,
    service_visit_id uuid REFERENCES service_visits(id) ON DELETE CASCADE,
    historical_event_id uuid REFERENCES historical_events(id) ON DELETE CASCADE,
    item_disposition boolean NOT NULL DEFAULT false,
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
         CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN item_disposition THEN 1 ELSE 0 END) = 1
        AND (NOT item_disposition OR task = 'csv')
    )
);
INSERT INTO capture_sources (id, created_at, updated_at, group_id, entity_id, attachment_id, document_id, usage_reading_id,
    service_visit_id, historical_event_id, digest, source_key, task, provider, model, source_location)
SELECT id, created_at, updated_at, group_id, entity_id, attachment_id, document_id, usage_reading_id,
    service_visit_id, historical_event_id, digest, source_key, task, provider, model, source_location
FROM old_capture_sources;
DROP TABLE old_capture_sources;
CREATE UNIQUE INDEX capturesource_group_id_entity_id_source_key ON capture_sources(group_id, entity_id, source_key);
CREATE INDEX capturesource_group_id_digest ON capture_sources(group_id, digest);
CREATE INDEX capturesource_attachment_id ON capture_sources(attachment_id);
CREATE INDEX capturesource_document_id ON capture_sources(document_id);
CREATE UNIQUE INDEX capturesource_usage_reading_id ON capture_sources(usage_reading_id);
CREATE UNIQUE INDEX capturesource_service_visit_id ON capture_sources(service_visit_id);
CREATE UNIQUE INDEX capturesource_historical_event_id ON capture_sources(historical_event_id);

-- +goose Down
ALTER TABLE capture_sources RENAME TO old_capture_sources;
CREATE TABLE capture_sources (
    id uuid PRIMARY KEY NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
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
INSERT INTO capture_sources (id, created_at, updated_at, group_id, entity_id, attachment_id, document_id, usage_reading_id,
    service_visit_id, historical_event_id, digest, source_key, task, provider, model, source_location)
SELECT id, created_at, updated_at, group_id, entity_id, attachment_id, document_id, usage_reading_id,
    service_visit_id, historical_event_id, digest, source_key, task, provider, model, source_location
FROM old_capture_sources WHERE NOT item_disposition;
DROP TABLE old_capture_sources;
CREATE UNIQUE INDEX capturesource_group_id_entity_id_source_key ON capture_sources(group_id, entity_id, source_key);
CREATE INDEX capturesource_group_id_digest ON capture_sources(group_id, digest);
CREATE INDEX capturesource_attachment_id ON capture_sources(attachment_id);
CREATE INDEX capturesource_document_id ON capture_sources(document_id);
CREATE UNIQUE INDEX capturesource_usage_reading_id ON capture_sources(usage_reading_id);
CREATE UNIQUE INDEX capturesource_service_visit_id ON capture_sources(service_visit_id);
CREATE UNIQUE INDEX capturesource_historical_event_id ON capture_sources(historical_event_id);

ALTER TABLE entities DROP COLUMN garage_disposition_notes;
ALTER TABLE entities DROP COLUMN garage_disposition_date;
ALTER TABLE entities DROP COLUMN garage_disposition_precision;
ALTER TABLE entities DROP COLUMN garage_disposition_kind;
