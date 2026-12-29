package sqlite3

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"
)

//nolint:gochecknoinits
func init() {
	goose.AddMigrationContext(Up20261231000026, Down20261231000026)
}

// Up20261231000026 preserves the fork version while accepting the column
// already added by upstream migration 20261226000000.
func Up20261231000026(ctx context.Context, tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pragma_table_info('entity_types') WHERE name = 'color')").Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err := tx.ExecContext(ctx, "ALTER TABLE entity_types ADD COLUMN color varchar(255) NULL")
	return err
}

// Down20261231000026 removes fork-added color unless upstream already created it.
func Down20261231000026(ctx context.Context, tx *sql.Tx) error {
	// An upstream installation may have already created the column.
	// Preserve it in that case; otherwise retain the original fork Down.
	var upstreamOnly bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 20261226120000)").Scan(&upstreamOnly); err != nil {
		return err
	}
	if upstreamOnly {
		return nil
	}
	_, err := tx.ExecContext(ctx, "ALTER TABLE entity_types DROP COLUMN color")
	return err
}
