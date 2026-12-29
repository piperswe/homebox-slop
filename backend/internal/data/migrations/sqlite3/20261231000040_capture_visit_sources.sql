-- +goose Up
-- Each accepted scan keeps its own provenance. The scoped source_key
-- remains unique, so identical bytes cannot create two financial records.
DROP INDEX capturesource_service_visit_id;
CREATE INDEX capturesource_service_visit_id ON capture_sources(service_visit_id);

-- +goose Down
-- Deliberately fail atomically if a visit already has multiple originals.
-- Application rollback uses the presentation flag without dropping evidence.
DROP INDEX capturesource_service_visit_id;
CREATE UNIQUE INDEX capturesource_service_visit_id ON capture_sources(service_visit_id);
