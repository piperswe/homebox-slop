package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

//nolint:gochecknoinits
func init() {
	goose.AddMigrationContext(Up20250112202302, Down20250112202302)
}

func Up20250112202302(ctx context.Context, tx *sql.Tx) error {
	// Let PostgreSQL resolve the relation and test column existence in the
	// same statement. A separate current_schema() check can inspect a
	// different table and can hide errors before the ALTER.
	_, err := tx.ExecContext(ctx, `
		ALTER TABLE "items" ADD COLUMN IF NOT EXISTS "sync_child_items_locations" boolean NOT NULL DEFAULT false;
	`)
	if err != nil {
		return fmt.Errorf("failed to execute migration: %w", err)
	}
	return nil
}

func Down20250112202302(ctx context.Context, tx *sql.Tx) error {
	// This migration is a no-op for Postgres.
	return nil
}
