package migrations_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

const legacyMergeVersion = 20260416120001
const legacyMergeCleanupVersion = 20261231000029
const legacyMarker = "_homebox_20260416120001_completed"

func legacyMergeFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "merge.db")+"?_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	fs, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, 20260322121200))
	legacyExec(t, db, `INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES('g1','2026-01-01','2026-01-01','G','usd')`)
	legacyExec(t, db, `INSERT INTO locations(id,created_at,updated_at,name,group_locations) VALUES('l1','2026-01-01','2026-01-01','Room','g1')`)
	legacyExec(t, db, `INSERT INTO items(id,created_at,updated_at,name,group_items,location_items) VALUES('i1','2026-01-01','2026-01-01','Thing','g1','l1')`)
	legacyExec(t, db, `INSERT INTO item_fields(id,created_at,updated_at,name,type,text_value,time_value,item_fields) VALUES('f1','2026-01-01','2026-01-01','Evidence','text','preserved','2026-01-01','i1')`)
	return db
}

func legacyExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	_, err := db.Exec(query)
	require.NoError(t, err)
}

func legacyCount(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(query).Scan(&count))
	return count
}

func legacyTableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&count))
	return count == 1
}

func assertLegacyIntact(t *testing.T, db *sql.DB, items int) {
	t.Helper()
	require.Equal(t, 1, legacyCount(t, db, `PRAGMA foreign_keys`))
	require.False(t, legacyTableExists(t, db, "entities"))
	require.False(t, legacyTableExists(t, db, "entity_types"))
	require.False(t, legacyTableExists(t, db, legacyMarker))
	require.False(t, legacyTableExists(t, db, legacyLocationEvidenceTable))
	require.Equal(t, items, legacyCount(t, db, `SELECT COUNT(*) FROM items`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM locations`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM item_fields WHERE id='f1' AND text_value='preserved'`))
	require.Zero(t, legacyCount(t, db, `SELECT COUNT(*) FROM sqlite_temp_master WHERE type='table' AND name='_location_mapping'`))
}

func assertLegacyMerged(t *testing.T, db *sql.DB) {
	t.Helper()
	require.Equal(t, 1, legacyCount(t, db, `PRAGMA foreign_keys`))
	require.Equal(t, 2, legacyCount(t, db, `SELECT COUNT(*) FROM entities`))
	require.Equal(t, 2, legacyCount(t, db, `SELECT COUNT(*) FROM entity_types`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM entities WHERE id='i1' AND entity_children='l1'`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM entity_fields WHERE id='f1' AND entity_fields='i1' AND text_value='preserved'`))
	require.Zero(t, legacyCount(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`))
}

func TestLegacyMergePinsConnection(t *testing.T) {
	db := legacyMergeFixture(t)
	// Each Exec called through DB would get a fresh connection, losing both
	// foreign_keys=OFF and the temporary mapping. The callback must pin one.
	db.SetMaxIdleConns(0)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion))
	assertLegacyMerged(t, db)
	require.True(t, legacyTableExists(t, db, legacyMarker))
}

func TestLegacyMergeCollisionLeavesLegacyData(t *testing.T) {
	db := legacyMergeFixture(t)
	legacyExec(t, db, `INSERT INTO items(id,created_at,updated_at,name,group_items,location_items) VALUES('l1','2026-01-01','2026-01-01','Collision','g1','l1')`)
	require.ErrorContains(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion), "overlapping IDs")
	assertLegacyIntact(t, db, 2)
	legacyExec(t, db, `DELETE FROM items WHERE id='l1'`)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion))
	assertLegacyMerged(t, db)
}

func TestLegacyMergeLateDDLFailureRollsBackAndRetries(t *testing.T) {
	db := legacyMergeFixture(t)
	// Deliberately obstruct the final attachment table recreation, after the
	// migration has dropped items, locations, item_fields and other old tables.
	legacyExec(t, db, `CREATE TABLE attachments_new(sentinel TEXT); INSERT INTO attachments_new VALUES ('do not delete')`)
	require.ErrorContains(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion), "create attachments_new")
	assertLegacyIntact(t, db, 1)
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM attachments_new WHERE sentinel='do not delete'`))
	legacyExec(t, db, `DROP TABLE attachments_new`)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion))
	assertLegacyMerged(t, db)
}

func TestLegacyMergeCanRetryAfterFailedGooseVersionStamp(t *testing.T) {
	db := legacyMergeFixture(t)
	// The no-tx Goose version INSERT happens only after callback commit.
	legacyExec(t, db, `CREATE TRIGGER fail_merge_stamp BEFORE INSERT ON goose_db_version WHEN NEW.version_id=20260416120001 BEGIN SELECT RAISE(ABORT,'simulate failed stamp'); END`)
	require.ErrorContains(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion), "simulate failed stamp")
	assertLegacyMerged(t, db)
	require.True(t, legacyTableExists(t, db, legacyMarker))
	require.Zero(t, legacyCount(t, db, `SELECT COUNT(*) FROM goose_db_version WHERE version_id=20260416120001`))
	legacyExec(t, db, `DROP TRIGGER fail_merge_stamp`)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion))
	assertLegacyMerged(t, db)
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM goose_db_version WHERE version_id=20260416120001`))
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeCleanupVersion))
	require.False(t, legacyTableExists(t, db, legacyMarker))
	require.Equal(t, 2, legacyCount(t, db, `SELECT COUNT(*) FROM entities`))
}

func TestLegacyMergeRefusesAmbiguousOldPartialSchema(t *testing.T) {
	db := legacyMergeFixture(t)
	legacyExec(t, db, `CREATE TABLE entities(sentinel TEXT); INSERT INTO entities VALUES ('old partial data')`)
	require.ErrorContains(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion), "existing partial entity merge")
	require.Equal(t, 1, legacyCount(t, db, `PRAGMA foreign_keys`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM entities WHERE sentinel='old partial data'`))
	require.Equal(t, 1, legacyCount(t, db, `SELECT COUNT(*) FROM items`))
}

func TestLegacyMergeCleanupAlreadyAppliedWithoutMarker(t *testing.T) {
	db := legacyMergeFixture(t)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeVersion))
	// Simulate a successful upgrade by the previous implementation: Goose
	// stamped it, but no marker existed in that version of the callback.
	legacyExec(t, db, `DROP TABLE _homebox_20260416120001_completed`)
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, 20261231000028))
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, legacyMergeCleanupVersion))
	require.False(t, legacyTableExists(t, db, legacyMarker))
	assertLegacyMerged(t, db)
}
