-- +goose Up
ALTER TABLE entities
    ADD COLUMN product_barcode text NOT NULL DEFAULT '',
    ADD COLUMN ai_description text NOT NULL DEFAULT '',
    ADD COLUMN search_fold_ai_description bytea DEFAULT ''::bytea,
    ADD COLUMN search_fold_product_barcode bytea DEFAULT ''::bytea;
-- Both sources are empty on every existing row and the fold of '' is ''. The
-- default fills those rows without firing a row trigger; it is then dropped so
-- a later row with no fold is NULL, which the startup repair looks for.
ALTER TABLE entities
    ALTER COLUMN search_fold_ai_description DROP DEFAULT,
    ALTER COLUMN search_fold_product_barcode DROP DEFAULT;
CREATE INDEX entity_product_barcode ON entities (product_barcode);
-- NULL for every collection that exists now: their legacy "Product Barcode"
-- custom fields are moved into product_barcode once at the next startup.
ALTER TABLE groups ADD COLUMN legacy_barcodes_moved_at timestamptz;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invalidate_search_folds_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.search_fold_write IS NOT DISTINCT FROM OLD.search_fold_write THEN
        IF NEW.name COLLATE "C" IS DISTINCT FROM OLD.name COLLATE "C" THEN
            NEW.search_fold_name = NULL;
        END IF;
        IF NEW.description COLLATE "C" IS DISTINCT FROM OLD.description COLLATE "C" THEN
            NEW.search_fold_description = NULL;
        END IF;
        IF NEW.serial_number COLLATE "C" IS DISTINCT FROM OLD.serial_number COLLATE "C" THEN
            NEW.search_fold_serial_number = NULL;
        END IF;
        IF NEW.model_number COLLATE "C" IS DISTINCT FROM OLD.model_number COLLATE "C" THEN
            NEW.search_fold_model_number = NULL;
        END IF;
        IF NEW.manufacturer COLLATE "C" IS DISTINCT FROM OLD.manufacturer COLLATE "C" THEN
            NEW.search_fold_manufacturer = NULL;
        END IF;
        IF NEW.notes COLLATE "C" IS DISTINCT FROM OLD.notes COLLATE "C" THEN
            NEW.search_fold_notes = NULL;
        END IF;
        IF NEW.purchase_from COLLATE "C" IS DISTINCT FROM OLD.purchase_from COLLATE "C" THEN
            NEW.search_fold_purchase_from = NULL;
        END IF;
        IF NEW.ai_description COLLATE "C" IS DISTINCT FROM OLD.ai_description COLLATE "C" THEN
            NEW.search_fold_ai_description = NULL;
        END IF;
        IF NEW.product_barcode COLLATE "C" IS DISTINCT FROM OLD.product_barcode COLLATE "C" THEN
            NEW.search_fold_product_barcode = NULL;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION invalidate_search_folds_entities() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.search_fold_write IS NOT DISTINCT FROM OLD.search_fold_write THEN
        IF NEW.name COLLATE "C" IS DISTINCT FROM OLD.name COLLATE "C" THEN
            NEW.search_fold_name = NULL;
        END IF;
        IF NEW.description COLLATE "C" IS DISTINCT FROM OLD.description COLLATE "C" THEN
            NEW.search_fold_description = NULL;
        END IF;
        IF NEW.serial_number COLLATE "C" IS DISTINCT FROM OLD.serial_number COLLATE "C" THEN
            NEW.search_fold_serial_number = NULL;
        END IF;
        IF NEW.model_number COLLATE "C" IS DISTINCT FROM OLD.model_number COLLATE "C" THEN
            NEW.search_fold_model_number = NULL;
        END IF;
        IF NEW.manufacturer COLLATE "C" IS DISTINCT FROM OLD.manufacturer COLLATE "C" THEN
            NEW.search_fold_manufacturer = NULL;
        END IF;
        IF NEW.notes COLLATE "C" IS DISTINCT FROM OLD.notes COLLATE "C" THEN
            NEW.search_fold_notes = NULL;
        END IF;
        IF NEW.purchase_from COLLATE "C" IS DISTINCT FROM OLD.purchase_from COLLATE "C" THEN
            NEW.search_fold_purchase_from = NULL;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
ALTER TABLE groups DROP COLUMN legacy_barcodes_moved_at;
DROP INDEX entity_product_barcode;
ALTER TABLE entities
    DROP COLUMN search_fold_product_barcode,
    DROP COLUMN search_fold_ai_description,
    DROP COLUMN ai_description,
    DROP COLUMN product_barcode;
