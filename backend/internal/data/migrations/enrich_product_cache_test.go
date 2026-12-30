package migrations_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEnrichProductCacheFresh(t *testing.T)   { testProductCacheMigration(t, false) }
func TestEnrichProductCacheUpgrade(t *testing.T) { testProductCacheMigration(t, true) }

func testProductCacheMigration(t *testing.T, upgrade bool) {
	const version = 20261231000054
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := prepareEnrichMigration(t, driver)
			var gid uuid.UUID
			if upgrade {
				require.NoError(t, goose.UpTo(db, driver, version-1))
				gid = insertEnrichGroup(t, db)
				require.NoError(t, goose.UpTo(db, driver, version))
			} else {
				require.NoError(t, goose.Up(db, driver))
				gid = insertEnrichGroup(t, db)
			}
			var n int
			check := func(want int) {
				require.NoError(t, db.QueryRow("SELECT count(*) FROM enrich_product_cache").Scan(&n))
				require.Equal(t, want, n)
			}
			check(0)
			insert := func(g, u uuid.UUID) error {
				_, err := db.Exec("INSERT INTO enrich_product_cache(id,created_at,updated_at,group_id,identity_key,stage,body) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2,$3,'documents','{}')", uuid.New(), g, u.String())
				return err
			}
			uid := uuid.New()
			require.NoError(t, insert(gid, uid))
			require.Error(t, insert(gid, uid))
			// Another identity gets a separate entry.
			require.NoError(t, insert(gid, uuid.New()))
			require.Error(t, insert(uuid.New(), uid))
			other := insertEnrichGroup(t, db)
			require.NoError(t, insert(other, uid))
			_, err := db.Exec("DELETE FROM groups WHERE id=$1", gid)
			require.NoError(t, err)
			check(1)
			if upgrade {
				require.NoError(t, goose.DownTo(db, driver, version-1))
				_, err = db.Exec("SELECT count(*) FROM enrich_product_cache")
				require.Error(t, err)
				require.NoError(t, goose.UpTo(db, driver, version))
				check(0)
				require.NoError(t, insert(other, uid))
			}
		})
	}
}
