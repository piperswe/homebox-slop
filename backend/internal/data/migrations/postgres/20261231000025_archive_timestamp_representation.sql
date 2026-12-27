-- +goose Up
-- PostgreSQL stores normalized typed timestamps already.
SELECT 1;

-- +goose Down
SELECT 1;
