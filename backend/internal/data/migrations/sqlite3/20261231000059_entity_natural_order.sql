-- +goose Up
ALTER TABLE entities ADD COLUMN natural_name_key TEXT NOT NULL DEFAULT '';
UPDATE entities SET natural_name_key = hb_natural(name);
-- +goose StatementBegin
CREATE TRIGGER entities_natural_name_insert AFTER INSERT ON entities
BEGIN
    UPDATE entities SET natural_name_key = hb_natural(NEW.name) WHERE id = NEW.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER entities_natural_name_update AFTER UPDATE OF name ON entities
WHEN OLD.name IS NOT NEW.name
BEGIN
    UPDATE entities SET natural_name_key = hb_natural(NEW.name) WHERE id = NEW.id;
END;
-- +goose StatementEnd
CREATE INDEX entities_group_natural_asc ON entities (group_entities, natural_name_key, lower(name), id);
CREATE INDEX entities_group_natural_desc ON entities (group_entities, natural_name_key DESC, lower(name) DESC, id);

-- +goose Down
DROP INDEX entities_group_natural_desc;
DROP INDEX entities_group_natural_asc;
DROP TRIGGER entities_natural_name_update;
DROP TRIGGER entities_natural_name_insert;
ALTER TABLE entities DROP COLUMN natural_name_key;
