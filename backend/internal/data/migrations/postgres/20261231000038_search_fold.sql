-- +goose Up
ALTER TABLE entities
    ADD COLUMN search_fold_write varchar(255),
    ADD COLUMN search_fold_name bytea,
    ADD COLUMN search_fold_description bytea,
    ADD COLUMN search_fold_serial_number bytea,
    ADD COLUMN search_fold_model_number bytea,
    ADD COLUMN search_fold_manufacturer bytea,
    ADD COLUMN search_fold_notes bytea,
    ADD COLUMN search_fold_purchase_from bytea;

-- +goose StatementBegin
CREATE FUNCTION invalidate_search_folds_entities() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER invalidate_search_folds_entities BEFORE UPDATE ON entities
    FOR EACH ROW EXECUTE FUNCTION invalidate_search_folds_entities();

ALTER TABLE tags
    ADD COLUMN search_fold_write varchar(255),
    ADD COLUMN search_fold_name bytea;

-- +goose StatementBegin
CREATE FUNCTION invalidate_search_folds_tags() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.search_fold_write IS NOT DISTINCT FROM OLD.search_fold_write THEN
        IF NEW.name COLLATE "C" IS DISTINCT FROM OLD.name COLLATE "C" THEN
            NEW.search_fold_name = NULL;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER invalidate_search_folds_tags BEFORE UPDATE ON tags
    FOR EACH ROW EXECUTE FUNCTION invalidate_search_folds_tags();

ALTER TABLE entity_fields
    ADD COLUMN search_fold_write varchar(255),
    ADD COLUMN search_fold_text_value bytea;

-- +goose StatementBegin
CREATE FUNCTION invalidate_search_folds_entity_fields() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.search_fold_write IS NOT DISTINCT FROM OLD.search_fold_write THEN
        IF NEW.text_value COLLATE "C" IS DISTINCT FROM OLD.text_value COLLATE "C" THEN
            NEW.search_fold_text_value = NULL;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER invalidate_search_folds_entity_fields BEFORE UPDATE ON entity_fields
    FOR EACH ROW EXECUTE FUNCTION invalidate_search_folds_entity_fields();

-- +goose Down
DROP TRIGGER invalidate_search_folds_entities ON entities;
DROP FUNCTION invalidate_search_folds_entities();
ALTER TABLE entities
    DROP COLUMN search_fold_write,
    DROP COLUMN search_fold_name,
    DROP COLUMN search_fold_description,
    DROP COLUMN search_fold_serial_number,
    DROP COLUMN search_fold_model_number,
    DROP COLUMN search_fold_manufacturer,
    DROP COLUMN search_fold_notes,
    DROP COLUMN search_fold_purchase_from;

DROP TRIGGER invalidate_search_folds_tags ON tags;
DROP FUNCTION invalidate_search_folds_tags();
ALTER TABLE tags
    DROP COLUMN search_fold_write,
    DROP COLUMN search_fold_name;

DROP TRIGGER invalidate_search_folds_entity_fields ON entity_fields;
DROP FUNCTION invalidate_search_folds_entity_fields();
ALTER TABLE entity_fields
    DROP COLUMN search_fold_write,
    DROP COLUMN search_fold_text_value;
