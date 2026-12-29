-- +goose Up
-- Every cost recorded so far came from a price the owner typed, so it is
-- an estimate. Every attempt recorded so far has been settled.
ALTER TABLE ai_usage ADD COLUMN estimated_micros bigint NOT NULL DEFAULT 0;
ALTER TABLE ai_usage ADD COLUMN settled bigint NOT NULL DEFAULT 0;
UPDATE ai_usage SET estimated_micros = cost_micros, settled = attempts;

-- +goose Down
ALTER TABLE ai_usage DROP COLUMN settled;
ALTER TABLE ai_usage DROP COLUMN estimated_micros;
