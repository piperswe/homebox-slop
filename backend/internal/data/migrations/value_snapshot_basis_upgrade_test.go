package migrations_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

// Existing points keep their figures. Only what is known about them is added.
func TestValueSnapshotBasisUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var db *sql.DB
			if dialect == config.DriverPostgres {
				db = openMigrationPostgres(t)
			} else {
				var err error
				db, err = sql.Open(config.DriverSqlite3, "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout=5000&_fk=1")
				require.NoError(t, err)
				t.Cleanup(func() { _ = db.Close() })
				db.SetMaxOpenConns(1)
			}
			fsys, err := migrations.Migrations(dialect)
			require.NoError(t, err)
			goose.SetBaseFS(fsys)
			require.NoError(t, goose.SetDialect(dialect))
			require.NoError(t, goose.UpTo(db, dialect, 20261231000040))

			ctx := context.Background()
			gid, now := uuid.New(), time.Now()
			_, err = db.ExecContext(ctx, "INSERT INTO groups (id, created_at, updated_at, name) VALUES ($1, $2, $2, 'Fixture group')", gid, now)
			require.NoError(t, err)
			for date, automatic := range map[string]bool{"2026-01-31": true, "2026-02-28": false} {
				_, err = db.ExecContext(ctx, `INSERT INTO value_snapshots (id, created_at, updated_at, date, total, household, item_count, automatic, group_id)
					VALUES ($1, $2, $2, $3, 120.5, 20.25, 7, $4, $5)`, uuid.New(), now, date, automatic, gid)
				require.NoError(t, err)
			}

			check := func(date string, automatic bool, estimated *float64) {
				t.Helper()
				var total, household float64
				var count int
				var gotAutomatic, newRule bool
				var gotEstimated *float64
				require.NoError(t, db.QueryRowContext(ctx, `SELECT total, household, item_count, automatic, estimated, includes_purchase_prices
					FROM value_snapshots WHERE date = $1`, date).Scan(&total, &household, &count, &gotAutomatic, &gotEstimated, &newRule))
				require.InDelta(t, 120.5, total, 0)
				require.InDelta(t, 20.25, household, 0)
				require.Equal(t, 7, count)
				require.Equal(t, automatic, gotAutomatic)
				require.Equal(t, estimated, gotEstimated)
				require.False(t, newRule)
			}
			require.NoError(t, goose.Up(db, dialect))
			known := 120.5
			check("2026-01-31", true, &known)
			check("2026-02-28", false, nil)

			// A point recorded since the upgrade is part purchase prices. Going back
			// and forth must not turn all of it into estimates.
			_, err = db.ExecContext(ctx, `INSERT INTO value_snapshots (id, created_at, updated_at, date, total, household, item_count, automatic, estimated, includes_purchase_prices, group_id)
				VALUES ($1, $2, $2, '2026-03-31', 120.5, 20.25, 7, true, 80, true, $3)`, uuid.New(), now, gid)
			require.NoError(t, err)

			require.NoError(t, goose.DownTo(db, dialect, 20261231000040))
			require.NoError(t, goose.Up(db, dialect))
			check("2026-01-31", true, &known)
			check("2026-02-28", false, nil)
			check("2026-03-31", false, nil)
		})
	}
}
