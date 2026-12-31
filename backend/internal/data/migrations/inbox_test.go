package migrations_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestInboxDismissalsFresh(t *testing.T)   { testInboxMigration(t, false) }
func TestInboxDismissalsUpgrade(t *testing.T) { testInboxMigration(t, true) }

func testInboxMigration(t *testing.T, upgrade bool) {
	const version = 20261231000053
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
				require.NoError(t, db.QueryRow("SELECT count(*) FROM inbox_dismissals").Scan(&n))
				require.Equal(t, want, n)
			}
			check(0)
			insert := func(g, u uuid.UUID) error {
				_, err := db.Exec("INSERT INTO inbox_dismissals(id,created_at,updated_at,group_id,dismissed_by,entry_id) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2,$3,'enrichment:1')", uuid.New(), g, u)
				return err
			}
			uid := uuid.New()
			require.NoError(t, insert(gid, uid))
			require.NoError(t, goose.Up(db, driver))
			require.NoError(t, db.QueryRow("SELECT count(*) FROM inbox_dismissals WHERE until IS NULL").Scan(&n))
			require.Equal(t, 1, n)
			require.Error(t, insert(gid, uid))
			// A dismissal covers the collection, so a second member's is a duplicate.
			require.Error(t, insert(gid, uuid.New()))
			require.Error(t, insert(uuid.New(), uid))
			other := insertEnrichGroup(t, db)
			require.NoError(t, insert(other, uid))
			_, err := db.Exec("DELETE FROM groups WHERE id=$1", gid)
			require.NoError(t, err)
			check(1)
			if upgrade {
				require.NoError(t, goose.DownTo(db, driver, version-1))
				_, err = db.Exec("SELECT count(*) FROM inbox_dismissals")
				require.Error(t, err)
				require.NoError(t, goose.UpTo(db, driver, version))
				check(0)
				require.NoError(t, insert(other, uid))
			}
		})
	}
}
