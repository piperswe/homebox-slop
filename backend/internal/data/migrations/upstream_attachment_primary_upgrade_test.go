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

func TestUpstreamAttachmentPrimaryRepairPreservesForkHistory(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:upstream-primary-upgrade?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	fsys, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.UpTo(db, config.DriverSqlite3, 20261231000043))

	var oldVersion int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM goose_db_version WHERE version_id = 20260513000000 AND is_applied = true").Scan(&oldVersion))
	require.Equal(t, 1, oldVersion)

	bad, good := uuid.New(), uuid.New()
	_, err = db.ExecContext(ctx, `INSERT INTO attachments (id, created_at, updated_at, type, title, path, mime_type, "primary") VALUES
		($1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'photo', 'Legacy', 'bad', 'image/jpeg', 'primary'),
		($2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'photo', 'Current', 'good', 'image/jpeg', true)`, bad, good)
	require.NoError(t, err)
	require.NoError(t, migrations.Up(ctx, db, config.DriverSqlite3))
	var primary bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT "primary" FROM attachments WHERE id = $1`, bad).Scan(&primary))
	require.False(t, primary)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT "primary" FROM attachments WHERE id = $1`, good).Scan(&primary))
	require.True(t, primary)
	require.NoError(t, migrations.Up(ctx, db, config.DriverSqlite3))
}
