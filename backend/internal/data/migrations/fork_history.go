package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"math"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// The fork shipped three additive migrations at versions earlier than later
// upstream releases. Apply these known gaps, not arbitrary missing migrations.
// Two upstream versions also collided with fork IDs for contact and value
// schema. Keep all recorded version IDs; reconcile only verified schema gaps.
func prepareDivergedHistory(ctx context.Context, db *sql.DB, driver string, fs embed.FS) error {
	if _, err := goose.EnsureDBVersionContext(ctx, db); err != nil {
		return err
	}
	applied, maxVersion, err := recordedVersions(ctx, db)
	if err != nil {
		return err
	}
	found, err := goose.CollectMigrations(driver, 0, math.MaxInt64)
	if err != nil {
		return err
	}
	var gaps []*goose.Migration
	for _, m := range found {
		if m.Version >= maxVersion || applied[m.Version] {
			continue
		}
		switch m.Version {
		case 20260513000000, 20261224000000, 20261225000000:
			gaps = append(gaps, m)
		default:
			return fmt.Errorf("unexpected missing migration %d before version %d", m.Version, maxVersion)
		}
	}
	if err := reconcileCollidingSchemas(ctx, db, driver, fs, applied); err != nil {
		return err
	}
	for _, m := range gaps {
		// Goose records the real migration after executing it transactionally.
		if err := m.UpContext(ctx, db); err != nil {
			return fmt.Errorf("apply fork migration %d: %w", m.Version, err)
		}
	}
	return nil
}

func recordedVersions(ctx context.Context, db *sql.DB) (map[int64]bool, int64, error) {
	// Goose's default schema history table; its migrator uses these same
	// recorded versions, not the order in which rows were inserted.
	rows, err := db.QueryContext(ctx, "SELECT version_id FROM goose_db_version")
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	applied := make(map[int64]bool)
	var maxVersion int64
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			return nil, 0, err
		}
		applied[version] = true
		maxVersion = max(maxVersion, version)
	}
	return applied, maxVersion, rows.Err()
}

func reconcileCollidingSchemas(ctx context.Context, db *sql.DB, driver string, fs embed.FS, applied map[int64]bool) error {
	if !applied[20261226000000] && !applied[20261227000000] {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	has := func(table, col string) (bool, error) {
		if driver == config.DriverSqlite3 {
			return sqliteHasColumn(ctx, tx, table, col)
		}
		var exists bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2)", table, col).Scan(&exists)
		return exists, err
	}
	if applied[20261226000000] {
		if err := reconcileContactSchema(ctx, tx, driver, fs, has); err != nil {
			return err
		}
	}
	// Only SQLite upstream used 20261227000000 (attachment flag repair).
	if driver == config.DriverSqlite3 && applied[20261227000000] {
		if err := reconcileValueSchema(ctx, tx, driver, fs, applied[20261226120000], has); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type hasHistoryColumn func(string, string) (bool, error)

func reconcileContactSchema(ctx context.Context, tx *sql.Tx, driver string, fs embed.FS, has hasHistoryColumn) error {
	message, err := has("groups", "contact_message")
	if err != nil {
		return err
	}
	details, err := has("groups", "contact_details")
	if err != nil {
		return err
	}
	if message && details {
		return nil
	}
	color, err := has("entity_types", "color")
	if err != nil {
		return err
	}
	if message || details || !color {
		return fmt.Errorf("inconsistent contact schema at colliding version 20261226000000")
	}
	return applyCollidingSQL(ctx, tx, fs, driver+"/20261226000000_add_group_contact.sql")
}

func reconcileValueSchema(ctx context.Context, tx *sql.Tx, driver string, fs embed.FS, upstreamWarranty bool, has hasHistoryColumn) error {
	tag, err := has("tags", "is_vehicle")
	if err != nil {
		return err
	}
	snapshot, err := has("value_snapshots", "id")
	if err != nil {
		return err
	}
	if tag && snapshot {
		return nil
	}
	warranty, err := has("entities", "notify_warranty_expiration")
	if err != nil {
		return err
	}
	if tag || snapshot || !upstreamWarranty || !warranty {
		return fmt.Errorf("inconsistent value schema at colliding version 20261227000000")
	}
	return applyCollidingSQL(ctx, tx, fs, driver+"/20261227000000_add_value_page.sql")
}

// These two specific embedded SQL migrations consist of transactional DDL.
// Reuse their actual Up statements without inserting duplicate history rows.
func applyCollidingSQL(ctx context.Context, tx *sql.Tx, fs embed.FS, path string) error {
	body, err := fs.ReadFile(path)
	if err != nil {
		return err
	}
	up, _, _ := strings.Cut(string(body), "-- +goose Down")
	_, err = tx.ExecContext(ctx, up)
	return err
}
