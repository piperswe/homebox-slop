-- +goose Up
DROP INDEX auth_roles_auth_tokens_roles_key;
CREATE UNIQUE INDEX auth_roles_token_role_key ON auth_roles (auth_tokens_roles, role);

-- +goose Down
-- If any token has multiple roles, creating the previous index fails
-- without discarding that token's authorization data.
CREATE UNIQUE INDEX auth_roles_auth_tokens_roles_key ON auth_roles (auth_tokens_roles);
DROP INDEX auth_roles_token_role_key;
