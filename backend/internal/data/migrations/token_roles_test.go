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

func TestAuthTokenRoleMigration(t *testing.T) {
	for _, engine := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(engine, func(t *testing.T) {
			var db *sql.DB
			if engine == config.DriverPostgres {
				db = openMigrationPostgres(t)
			} else {
				var err error
				db, err = sql.Open(config.DriverSqlite3, "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1")
				require.NoError(t, err)
				db.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = db.Close() })
			}
			fsys, err := migrations.Migrations(engine)
			require.NoError(t, err)
			goose.SetBaseFS(fsys)
			require.NoError(t, goose.SetDialect(engine))
			require.NoError(t, goose.UpTo(db, engine, 20261231000032))
			id := uuid.New()
			_, err = db.Exec(`INSERT INTO auth_tokens (id, created_at, updated_at, expires_at, token)
				VALUES ($1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, $2)`, id, []byte("migration-fixture"))
			require.NoError(t, err)
			const addRole = "INSERT INTO auth_roles (auth_tokens_roles, role) VALUES ($1, $2)"
			_, err = db.Exec(addRole, id, "user")
			require.NoError(t, err)
			require.NoError(t, goose.UpTo(db, engine, 20261231000033))
			_, err = db.Exec(addRole, id, "admin")
			require.NoError(t, err)
			_, err = db.Exec(addRole, id, "user")
			require.Error(t, err)
			var count int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM auth_roles WHERE auth_tokens_roles = $1", id).Scan(&count))
			require.Equal(t, 2, count)
			_, err = db.Exec("DELETE FROM auth_tokens WHERE id = $1", id)
			require.NoError(t, err)
			require.NoError(t, db.QueryRow("SELECT count(*) FROM auth_roles WHERE auth_tokens_roles = $1", id).Scan(&count))
			require.Zero(t, count)
		})
	}
}
