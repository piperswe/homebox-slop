-- +goose Up
-- One row per recorded provider attempt, so recording its cost again after
-- an unclear commit changes nothing. Rows hold no collection or request data.
CREATE TABLE ai_settlements (
    id text NOT NULL PRIMARY KEY,
    created_at bigint NOT NULL
);
CREATE INDEX ai_settlements_created_at ON ai_settlements (created_at);

-- +goose Down
DROP TABLE ai_settlements;
