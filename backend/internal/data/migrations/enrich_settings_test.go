package migrations_test

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	enrichSettingsMigration = 20261231000050
	// The newest migration on the baseline. Starting below the two migrations
	// that precede this one keeps the upgrade test valid with or without them.
	beforeEnrichment = 20261231000044
)

// prepareEnrichMigration opens an empty database and points goose at the
// migrations of its dialect.
func prepareEnrichMigration(t *testing.T, driver string) *sql.DB {
	t.Helper()
	var db *sql.DB
	if driver == config.DriverPostgres {
		db = openMigrationPostgres(t)
	} else {
		var err error
		db, err = sql.Open(driver, "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1")
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
	}
	fs, err := migrations.Migrations(driver)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(driver))
	return db
}

func insertEnrichGroup(t *testing.T, db *sql.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Enrichment test','usd')`, id)
	require.NoError(t, err)
	return id
}

// assertEnrichSettingsTables exercises the shape both installs must share.
func assertEnrichSettingsTables(t *testing.T, db *sql.DB, a, b uuid.UUID) {
	t.Helper()
	const settings = `INSERT INTO enrich_settings(id,created_at,updated_at,group_id) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2)`
	for _, gid := range []uuid.UUID{a, b} {
		_, err := db.Exec(settings, uuid.New(), gid)
		require.NoError(t, err)
	}
	var (
		version, parallelism int
		body                 string
	)
	require.NoError(t, db.QueryRow(`SELECT version, body, parallelism FROM enrich_settings WHERE group_id=$1`, a).Scan(&version, &body, &parallelism))
	require.Equal(t, 1, version)
	require.Equal(t, "{}", body)
	require.Equal(t, 2, parallelism)

	// One settings row per collection.
	_, err := db.Exec(settings, uuid.New(), a)
	require.Error(t, err)
	// A settings row needs a collection.
	_, err = db.Exec(settings, uuid.New(), uuid.New())
	require.Error(t, err)
	// The slot counter was dropped: running rows are counted instead.
	_, err = db.Exec(`UPDATE enrich_settings SET in_flight = 0`)
	require.Error(t, err)

	const secret = `INSERT INTO enrich_secrets(id,created_at,updated_at,group_id,name,sealed) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2,$3,$4)`
	for _, gid := range []uuid.UUID{a, b} {
		_, err = db.Exec(secret, uuid.New(), gid, "exa", []byte{0x00, 0x01, 0xff})
		require.NoError(t, err)
	}
	var sealed []byte
	require.NoError(t, db.QueryRow(`SELECT sealed, version FROM enrich_secrets WHERE group_id=$1 AND name='exa'`, a).Scan(&sealed, &version))
	require.Equal(t, []byte{0x00, 0x01, 0xff}, sealed)
	require.Equal(t, 1, version)
	// One secret per name in a collection.
	_, err = db.Exec(secret, uuid.New(), a, "exa", []byte{0x02})
	require.Error(t, err)
	_, err = db.Exec(secret, uuid.New(), a, "kagi", []byte{0x02})
	require.NoError(t, err)

	// Deleting a collection removes its settings and secrets, and no one else's.
	_, err = db.Exec(`DELETE FROM groups WHERE id=$1`, a)
	require.NoError(t, err)
	for table, want := range map[string]int{"enrich_settings": 1, "enrich_secrets": 1} {
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM `+table).Scan(&n))
		require.Equal(t, want, n, table)
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM `+table+` WHERE group_id=$1`, b).Scan(&n))
		require.Equal(t, 1, n, table)
	}
}

func TestEnrichSettingsUpgrade(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := prepareEnrichMigration(t, driver)
			require.NoError(t, goose.UpTo(db, driver, beforeEnrichment))
			a, b := insertEnrichGroup(t, db), insertEnrichGroup(t, db)
			require.NoError(t, goose.UpTo(db, driver, enrichSettingsMigration))

			// An upgrade creates no rows: a collection without one reads defaults.
			var n int
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM enrich_settings`).Scan(&n))
			require.Zero(t, n)
			assertEnrichSettingsTables(t, db, a, b)

			// Down removes both tables and leaves the collections alone; Up restores them.
			require.NoError(t, goose.DownTo(db, driver, enrichSettingsMigration-1))
			_, err := db.Exec(`SELECT count(*) FROM enrich_settings`)
			require.Error(t, err)
			_, err = db.Exec(`SELECT count(*) FROM enrich_secrets`)
			require.Error(t, err)
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM groups WHERE id=$1`, b).Scan(&n))
			require.Equal(t, 1, n)
			require.NoError(t, goose.UpTo(db, driver, enrichSettingsMigration))
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM enrich_settings`).Scan(&n))
			require.Zero(t, n)
		})
	}
}

func TestEnrichSettingsFresh(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := prepareEnrichMigration(t, driver)
			require.NoError(t, goose.Up(db, driver))
			version, err := goose.GetDBVersion(db)
			require.NoError(t, err)
			require.GreaterOrEqual(t, version, int64(enrichSettingsMigration))
			assertEnrichSettingsTables(t, db, insertEnrichGroup(t, db), insertEnrichGroup(t, db))
		})
	}
}
