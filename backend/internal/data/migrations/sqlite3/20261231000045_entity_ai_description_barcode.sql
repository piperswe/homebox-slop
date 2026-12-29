-- +goose Up
ALTER TABLE entities ADD COLUMN product_barcode text NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN ai_description text NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN search_fold_ai_description blob;
ALTER TABLE entities ADD COLUMN search_fold_product_barcode blob;
CREATE INDEX entity_product_barcode ON entities (product_barcode);
-- NULL for every collection that exists now: their legacy "Product Barcode"
-- custom fields are moved into product_barcode once at the next startup.
ALTER TABLE groups ADD COLUMN legacy_barcodes_moved_at datetime;

-- +goose Down
ALTER TABLE groups DROP COLUMN legacy_barcodes_moved_at;
DROP INDEX entity_product_barcode;
ALTER TABLE entities DROP COLUMN search_fold_product_barcode;
ALTER TABLE entities DROP COLUMN search_fold_ai_description;
ALTER TABLE entities DROP COLUMN ai_description;
ALTER TABLE entities DROP COLUMN product_barcode;
