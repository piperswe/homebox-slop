package migrations_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func openMigrationPostgres(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_URL to a disposable PostgreSQL server with a CREATEDB role")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	database := "inventory_mig_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+database)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.ExecContext(ctx, "DROP DATABASE "+database)
		require.NoError(t, err)
	})
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	parsed.Path = "/" + database
	db, err := sql.Open("pgx", parsed.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestAttachmentSchemaUpgradePostgres(t *testing.T) {
	ctx := context.Background()
	db := openMigrationPostgres(t)
	fsys, err := migrations.Migrations(config.DriverPostgres)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(config.DriverPostgres))
	require.NoError(t, goose.UpTo(db, config.DriverPostgres, 20261231000026))

	nullID, validID := uuid.New(), uuid.New()
	const validMIME = "image/png"
	for _, row := range []struct {
		id   uuid.UUID
		mime any
	}{
		{nullID, nil},
		{validID, validMIME},
	} {
		_, err = db.ExecContext(ctx, `INSERT INTO attachments (id, created_at, updated_at, type, title, path, mime_type)
			VALUES ($1, now(), now(), 'photo', 'Fixture', 'fixture.png', $2)`, row.id, row.mime)
		require.NoError(t, err)
	}

	require.NoError(t, goose.Up(db, config.DriverPostgres))
	const mimeQuery = "SELECT mime_type FROM attachments WHERE id = $1"
	var mime string
	require.NoError(t, db.QueryRowContext(ctx, mimeQuery, nullID).Scan(&mime))
	require.Equal(t, "application/octet-stream", mime)
	require.NoError(t, db.QueryRowContext(ctx, mimeQuery, validID).Scan(&mime))
	require.Equal(t, validMIME, mime)
	_, err = db.ExecContext(ctx, "UPDATE attachments SET mime_type = NULL WHERE id = $1", validID)
	require.Error(t, err)

	for _, name := range []string{"idx_attachments_entity_id", "idx_attachments_path", "idx_attachments_type", "idx_attachments_thumbnail"} {
		var present bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'attachments' AND indexname = $1)", name).Scan(&present))
		require.True(t, present, "missing index %s", name)
	}
}
