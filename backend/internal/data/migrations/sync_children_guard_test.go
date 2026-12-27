package migrations_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSyncChildColumnResolvedRelation(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "missing"
		if existing {
			name = "existing"
		}
		t.Run(name, func(t *testing.T) {
			db := openMigrationPostgres(t)
			ctx := context.Background()
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			_, err = tx.ExecContext(ctx, `CREATE SCHEMA fixture_app; CREATE SCHEMA fixture_unrelated;
				CREATE TABLE public.items(id integer);
				CREATE TABLE fixture_unrelated.items(id integer, sync_child_items_locations boolean NOT NULL DEFAULT false);
				SET LOCAL search_path = fixture_app, public, fixture_unrelated`)
			require.NoError(t, err)
			_, err = tx.ExecContext(ctx, `INSERT INTO public.items VALUES(1)`)
			require.NoError(t, err)
			if existing {
				_, err = tx.ExecContext(ctx, `ALTER TABLE public.items ADD COLUMN sync_child_items_locations boolean NOT NULL DEFAULT false;
					UPDATE public.items SET sync_child_items_locations=true`)
				require.NoError(t, err)
			}
			require.NoError(t, postgres.Up20250112202302(ctx, tx))
			require.NoError(t, postgres.Up20250112202302(ctx, tx))
			var got bool
			require.NoError(t, tx.QueryRowContext(ctx, `SELECT sync_child_items_locations FROM public.items WHERE id=1`).Scan(&got))
			require.Equal(t, existing, got)
		})
	}
}

// A single DDL statement has no separate guard query whose error can be
// swallowed or misreported by a second statement.
type syncGuardDriver struct {
	queryCalls, execCalls int
	execErr               error
}

func (d *syncGuardDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d *syncGuardDriver) Driver() driver.Driver                        { return d }
func (d *syncGuardDriver) Open(string) (driver.Conn, error)             { return d, nil }
func (d *syncGuardDriver) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (d *syncGuardDriver) Close() error              { return nil }
func (d *syncGuardDriver) Begin() (driver.Tx, error) { return d, nil }
func (d *syncGuardDriver) Commit() error             { return nil }
func (d *syncGuardDriver) Rollback() error           { return nil }
func (d *syncGuardDriver) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	d.queryCalls++
	return nil, errors.New("unexpected guard query failure")
}
func (d *syncGuardDriver) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	d.execCalls++
	return driver.RowsAffected(0), d.execErr
}

func TestSyncChildColumnSingleDDLPropagatesError(t *testing.T) {
	ctx := context.Background()
	sentinel := errors.New("synthetic DDL failure")
	for _, execErr := range []error{nil, sentinel} {
		d := &syncGuardDriver{execErr: execErr}
		db := sql.OpenDB(d)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		err = postgres.Up20250112202302(ctx, tx)
		if execErr == nil {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, sentinel)
		}
		require.Zero(t, d.queryCalls)
		require.Equal(t, 1, d.execCalls)
		require.NoError(t, tx.Rollback())
		require.NoError(t, db.Close())
	}
}

// Reproduce the historical merge against a real pre-merge Goose schema, with
// the table resolved in a later search-path entry. Cover all three valid
// starting states instead of assuming the older column is always present.
func TestLegacyMergeSyncChildColumnResolvedRelation(t *testing.T) {
	for _, state := range []string{"legacy", "renamed", "missing"} {
		t.Run(state, func(t *testing.T) {
			db := legacyLocationDB(t, config.DriverPostgres)
			fixture := seedLegacyChildLocations(t, db)
			ctx := context.Background()
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			_, err = tx.ExecContext(ctx, `CREATE SCHEMA fixture_app; CREATE SCHEMA fixture_unrelated;
				CREATE TABLE fixture_unrelated.entities(id integer, sync_child_items_locations boolean NOT NULL DEFAULT false);
				SET LOCAL search_path = fixture_app, public, fixture_unrelated`)
			require.NoError(t, err)
			_, err = tx.ExecContext(ctx, `UPDATE public.items SET sync_child_items_locations=true WHERE id=$1`, fixture.parent)
			require.NoError(t, err)
			switch state {
			case "renamed":
				_, err = tx.ExecContext(ctx, `ALTER TABLE public.items RENAME COLUMN sync_child_items_locations TO sync_child_entity_locations`)
			case "missing":
				_, err = tx.ExecContext(ctx, `ALTER TABLE public.items DROP COLUMN sync_child_items_locations`)
			}
			require.NoError(t, err)
			require.NoError(t, postgres.Up20260402120000(ctx, tx))
			var got, oldPresent, newPresent bool
			require.NoError(t, tx.QueryRowContext(ctx, `SELECT sync_child_entity_locations FROM public.entities WHERE id=$1`, fixture.parent).Scan(&got))
			require.Equal(t, state != "missing", got)
			require.NoError(t, tx.QueryRowContext(ctx, `SELECT
				EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='public.entities'::regclass AND attname='sync_child_items_locations' AND NOT attisdropped),
				EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='public.entities'::regclass AND attname='sync_child_entity_locations' AND NOT attisdropped)`).Scan(&oldPresent, &newPresent))
			require.False(t, oldPresent)
			require.True(t, newPresent)
		})
	}
}

// Both engines preserve the user's true/false settings through the complete
// upgrade, with the ordinary single-schema path as well as the PG multi-schema
// callback cases above.
func TestLegacySyncChildSettingFullUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := legacyLocationDB(t, dialect)
			fixture := seedLegacyChildLocations(t, db)
			_, err := db.Exec(`UPDATE items SET sync_child_items_locations=true WHERE id=$1`, fixture.parent)
			require.NoError(t, err)
			require.NoError(t, goose.Up(db, dialect))
			var got bool
			require.NoError(t, db.QueryRow(`SELECT sync_child_entity_locations FROM entities WHERE id=$1`, fixture.parent).Scan(&got))
			require.True(t, got)
			require.NoError(t, db.QueryRow(`SELECT sync_child_entity_locations FROM entities WHERE id=$1`, fixture.child).Scan(&got))
			require.False(t, got)
		})
	}
}
