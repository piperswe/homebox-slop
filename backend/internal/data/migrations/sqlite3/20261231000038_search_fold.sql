-- +goose Up
ALTER TABLE entities ADD COLUMN search_fold_write varchar(255);
ALTER TABLE entities ADD COLUMN search_fold_name blob;
ALTER TABLE entities ADD COLUMN search_fold_description blob;
ALTER TABLE entities ADD COLUMN search_fold_serial_number blob;
ALTER TABLE entities ADD COLUMN search_fold_model_number blob;
ALTER TABLE entities ADD COLUMN search_fold_manufacturer blob;
ALTER TABLE entities ADD COLUMN search_fold_notes blob;
ALTER TABLE entities ADD COLUMN search_fold_purchase_from blob;
ALTER TABLE tags ADD COLUMN search_fold_write varchar(255);
ALTER TABLE tags ADD COLUMN search_fold_name blob;
ALTER TABLE entity_fields ADD COLUMN search_fold_write varchar(255);
ALTER TABLE entity_fields ADD COLUMN search_fold_text_value blob;

-- +goose Down
ALTER TABLE entities DROP COLUMN search_fold_name;
ALTER TABLE entities DROP COLUMN search_fold_description;
ALTER TABLE entities DROP COLUMN search_fold_serial_number;
ALTER TABLE entities DROP COLUMN search_fold_model_number;
ALTER TABLE entities DROP COLUMN search_fold_manufacturer;
ALTER TABLE entities DROP COLUMN search_fold_notes;
ALTER TABLE entities DROP COLUMN search_fold_purchase_from;
ALTER TABLE entities DROP COLUMN search_fold_write;
ALTER TABLE tags DROP COLUMN search_fold_name;
ALTER TABLE tags DROP COLUMN search_fold_write;
ALTER TABLE entity_fields DROP COLUMN search_fold_text_value;
ALTER TABLE entity_fields DROP COLUMN search_fold_write;
