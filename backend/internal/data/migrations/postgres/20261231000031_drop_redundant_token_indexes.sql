-- +goose Up
DROP INDEX IF EXISTS apikey_token;
DROP INDEX IF EXISTS federatedtoken_token;

-- +goose Down
CREATE INDEX IF NOT EXISTS apikey_token ON api_keys (token);
CREATE INDEX IF NOT EXISTS federatedtoken_token ON federated_tokens (token);
