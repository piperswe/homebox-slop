-- +goose Up
CREATE INDEX entities_parent_group ON entities (entity_children, group_entities);

-- +goose Down
DROP INDEX entities_parent_group;
