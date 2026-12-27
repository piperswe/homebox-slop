-- +goose Up
ALTER TABLE entities ADD COLUMN merge_values_transferred BOOLEAN NOT NULL DEFAULT FALSE;
