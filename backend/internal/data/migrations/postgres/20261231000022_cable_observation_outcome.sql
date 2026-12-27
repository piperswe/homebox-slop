-- +goose Up
ALTER TABLE cable_evidences ADD COLUMN outcome text NOT NULL DEFAULT 'not_attempted'
    CHECK (outcome IN ('pass','fail','inconclusive','error','not_attempted'));

-- +goose Down
ALTER TABLE cable_evidences DROP COLUMN outcome;
