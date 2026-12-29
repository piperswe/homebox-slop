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

func TestAISettingsUpgrade(t *testing.T) {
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
			require.NoError(t, goose.UpTo(db, driver, 20261231000041))
			a, b := uuid.New(), uuid.New()
			for _, id := range []uuid.UUID{a, b} {
				_, err = db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'AI test','usd')`, id)
				require.NoError(t, err)
			}
			require.NoError(t, goose.UpTo(db, driver, 20261231000043))
			var n int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_settings").Scan(&n))
			require.Zero(t, n)
			_, err = db.Exec("INSERT INTO ai_settings(group_id) VALUES($1),($2)", a, b)
			require.NoError(t, err)
			_, err = db.Exec("INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,1,1,'{}')", a)
			require.NoError(t, err)
			const job = "INSERT INTO ai_index_jobs(group_id,revision,request_key,status) VALUES($1,1,'start','queued')"
			_, err = db.Exec(job, b)
			require.Error(t, err)
			_, err = db.Exec(job, a)
			require.NoError(t, err)
			_, err = db.Exec("INSERT INTO ai_secrets(group_id,connection_id,version,destination,ciphertext) VALUES($1,'same',1,'test','test'),($2,'same',1,'test','test')", a, b)
			require.NoError(t, err)
			_, err = db.Exec("UPDATE ai_settings SET active_revision=1, pending_revision=1, previous_revision=1, previous_until=99 WHERE group_id=$1", a)
			require.NoError(t, err)
			require.NoError(t, goose.UpTo(db, driver, 20261231000045))
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_settings WHERE group_id=$1 AND active_revision=1 AND pending_revision=0 AND previous_revision=0 AND previous_until=0", a).Scan(&n))
			require.Equal(t, 1, n)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_secrets").Scan(&n))
			require.Zero(t, n)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_index_jobs WHERE status='cancelled'").Scan(&n))
			require.Equal(t, 1, n)
			_, err = db.Exec("INSERT INTO ai_secrets(group_id,connection_id,version,destination,credential) VALUES($1,'same',1,'test','test'),($2,'same',1,'test','test')", a, b)
			require.NoError(t, err)
			_, err = db.Exec("DELETE FROM groups WHERE id=$1", a)
			require.NoError(t, err)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_index_jobs").Scan(&n))
			require.Zero(t, n)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_secrets WHERE group_id=$1", b).Scan(&n))
			require.Equal(t, 1, n)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM ai_secrets WHERE group_id=$1", a).Scan(&n))
			require.Zero(t, n)
			require.NoError(t, goose.Down(db, driver))
			require.NoError(t, goose.Down(db, driver))
			require.NoError(t, goose.Down(db, driver))
			require.NoError(t, goose.Down(db, driver))
		})
	}
}
