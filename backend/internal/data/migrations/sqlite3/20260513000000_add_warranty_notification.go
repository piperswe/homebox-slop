package sqlite3

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

//nolint:gochecknoinits
func init() {
	goose.AddMigrationContext(Up20260513000000, Down20260513000000)
}

// Up20260513000000 retains the migration version shipped by this fork.
// A legacy schema may already contain the column, and SQLite has no
// ADD COLUMN IF NOT EXISTS.
func Up20260513000000(ctx context.Context, tx *sql.Tx) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pragma_table_info('entities') WHERE name = 'notify_warranty_expiration'
		);
	`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check for notify_warranty_expiration: %w", err)
	}
	if exists {
		return nil
	}

	_, err = tx.ExecContext(ctx, `ALTER TABLE entities ADD COLUMN notify_warranty_expiration bool default false not null;`)
	if err != nil {
		return fmt.Errorf("add notify_warranty_expiration: %w", err)
	}
	return nil
}

// Down20260513000000 leaves the warranty column intact, matching the historical no-op downgrade.
func Down20260513000000(_ context.Context, _ *sql.Tx) error {
	return nil
}
