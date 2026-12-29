-- +goose Up
CREATE INDEX entities_group_name_id ON entities (group_entities, lower(name), id);
CREATE INDEX entities_group_active_prices ON entities (group_entities, archived, purchase_price, estimated_market_value) INCLUDE (entity_type_entities, garage_disposition_kind, sold_date);

-- +goose Down
DROP INDEX entities_group_active_prices;
DROP INDEX entities_group_name_id;
