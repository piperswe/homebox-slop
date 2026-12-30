-- +goose Up
CREATE TABLE enrich_product_cache (
    id uuid NOT NULL PRIMARY KEY,
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    group_id uuid NOT NULL CONSTRAINT enrich_product_cache_group REFERENCES "groups"(id) ON DELETE CASCADE,
    identity_key varchar(64) NOT NULL,
    stage varchar(16) NOT NULL,
    body text NOT NULL
);
CREATE UNIQUE INDEX enrich_product_cache_identity_stage ON enrich_product_cache (group_id, identity_key, stage);
CREATE INDEX enrich_product_cache_updated_at ON enrich_product_cache (updated_at);

-- +goose Down
DROP TABLE enrich_product_cache;
