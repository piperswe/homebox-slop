-- +goose Up
CREATE TABLE demo_inventory_seeds (
    user_id uuid NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    group_id uuid REFERENCES groups (id) ON DELETE SET NULL,
    completed boolean NOT NULL DEFAULT false
);

-- +goose Down
DROP TABLE demo_inventory_seeds;
