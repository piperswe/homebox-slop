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

ALTER TABLE capture_sources ADD COLUMN item_disposition boolean NOT NULL DEFAULT false;
ALTER TABLE capture_sources DROP CONSTRAINT capture_source_one_target;
ALTER TABLE capture_sources ADD CONSTRAINT capture_source_one_target CHECK (
        (CASE WHEN usage_reading_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN service_visit_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN item_disposition THEN 1 ELSE 0 END) = 1
        AND (NOT item_disposition OR task = 'csv')
    );

-- +goose Down
DELETE FROM capture_sources WHERE item_disposition;
ALTER TABLE capture_sources DROP CONSTRAINT capture_source_one_target;
ALTER TABLE capture_sources DROP COLUMN item_disposition;
ALTER TABLE capture_sources ADD CONSTRAINT capture_source_one_target CHECK (
        (CASE WHEN usage_reading_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN service_visit_id IS NULL THEN 0 ELSE 1 END +
         CASE WHEN historical_event_id IS NULL THEN 0 ELSE 1 END) = 1
    );

ALTER TABLE entities DROP COLUMN garage_disposition_notes;
ALTER TABLE entities DROP COLUMN garage_disposition_date;
ALTER TABLE entities DROP COLUMN garage_disposition_precision;
ALTER TABLE entities DROP COLUMN garage_disposition_kind;
