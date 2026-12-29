package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func forkHistoryFixture(t *testing.T, driver string) *sql.DB {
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
	// Begin with a real pre-divergence schema, then model the upstream
	// versions that shipped without the fork-specific additions.
	require.NoError(t, goose.UpTo(db, driver, 20261210000000))
	for _, q := range []string{
		"ALTER TABLE entities DROP COLUMN notify_warranty_expiration",
		"DELETE FROM goose_db_version WHERE version_id = 20260513000000",
		"ALTER TABLE entity_types ADD COLUMN color varchar(255) NULL",
		"INSERT INTO goose_db_version(version_id,is_applied) VALUES(20261226000000,true)",
		"ALTER TABLE entities ADD COLUMN notify_warranty_expiration boolean NOT NULL DEFAULT false",
		"INSERT INTO goose_db_version(version_id,is_applied) VALUES(20261226120000,true)",
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	if driver == config.DriverSqlite3 {
		_, err := db.Exec("INSERT INTO goose_db_version(version_id,is_applied) VALUES(20261227000000,true)")
		require.NoError(t, err)
	}
	return db
}

func TestUpReconcilesDivergedUpstreamHistory(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := forkHistoryFixture(t, driver)
			// The upstream color column already exists and its data survives.
			groupID, typeID := uuid.New(), uuid.New()
			_, err := db.Exec("INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Fixture group','usd')", groupID)
			require.NoError(t, err)
			_, err = db.Exec("INSERT INTO entity_types(id,created_at,updated_at,name,group_entity_types,color) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Fixture type',$2,'purple')", typeID, groupID)
			require.NoError(t, err)
			require.NoError(t, migrations.Up(context.Background(), db, driver))
			require.NoError(t, migrations.Up(context.Background(), db, driver))
			var color string
			require.NoError(t, db.QueryRow("SELECT color FROM entity_types WHERE id=$1", typeID).Scan(&color))
			require.Equal(t, "purple", color)
			for _, q := range []string{
				"SELECT count(contact_message), count(contact_details) FROM groups",
				"SELECT count(estimated_market_value), count(notify_warranty_expiration) FROM entities",
				"SELECT count(is_vehicle), count(id) FROM tags",
				"SELECT count(estimated), count(includes_purchase_prices) FROM value_snapshots",
				"SELECT count(vector), count(entity_id) FROM entity_embeddings",
			} {
				var a, b int
				require.NoError(t, db.QueryRow(q).Scan(&a, &b), q)
			}
			for _, version := range []int64{20260513000000, 20261224000000, 20261225000000, 20261226000000, 20261226120000, 20261227000000} {
				var n int
				require.NoError(t, db.QueryRow("SELECT count(*) FROM goose_db_version WHERE version_id=$1", version).Scan(&n))
				require.Equal(t, 1, n, "version %d", version)
			}
		})
	}
}

func TestUpRejectsUnexpectedMigrationGap(t *testing.T) {
	db := forkHistoryFixture(t, config.DriverSqlite3)
	_, err := db.Exec("DELETE FROM goose_db_version WHERE version_id=20260821000000")
	require.NoError(t, err)
	require.ErrorContains(t, migrations.Up(context.Background(), db, config.DriverSqlite3), "unexpected missing migration 20260821000000")
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM goose_db_version WHERE version_id=20260513000000").Scan(&n))
	require.Zero(t, n, "no known gap should be applied before rejecting an unknown gap")
}
