-- +goose Up
CREATE TABLE demo_inventory_seeds (
    user_id uuid NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE demo_inventory_seeds;
