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

// Usage recorded before costs had a source keeps its amount as an estimate.
func TestAICostSourceUpgrade(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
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
			require.NoError(t, goose.UpTo(db, driver, 20261231000045))
			group := uuid.New()
			_, err = db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'AI test','usd')`, group)
			require.NoError(t, err)
			_, err = db.Exec("INSERT INTO ai_settings(group_id) VALUES($1)", group)
			require.NoError(t, err)
			_, err = db.Exec(`INSERT INTO ai_usage(group_id,day,principal,feature,profile_id,reserved,attempts,cost_micros,unknown_cost)
 VALUES($1,'2026-12-01',$1,'search','p1',5,3,50,1)`, group)
			require.NoError(t, err)
			require.NoError(t, goose.UpTo(db, driver, 20261231000046))
			var estimated, settled int64
			require.NoError(t, db.QueryRow("SELECT estimated_micros,settled FROM ai_usage WHERE group_id=$1", group).Scan(&estimated, &settled))
			require.EqualValues(t, 50, estimated)
			require.EqualValues(t, 3, settled)
			_, err = db.Exec(`INSERT INTO ai_usage(group_id,day,principal,feature,profile_id) VALUES($1,'2026-12-02',$1,'search','p1')`, group)
			require.NoError(t, err)
			require.NoError(t, db.QueryRow("SELECT estimated_micros,settled FROM ai_usage WHERE group_id=$1 AND day='2026-12-02'", group).Scan(&estimated, &settled))
			require.Zero(t, estimated+settled)
			require.NoError(t, goose.Down(db, driver))
			var cost int64
			require.NoError(t, db.QueryRow("SELECT cost_micros FROM ai_usage WHERE group_id=$1 AND day='2026-12-01'", group).Scan(&cost))
			require.EqualValues(t, 50, cost)
		})
	}
}
