package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSetupPostgresDatabaseURL(t *testing.T) {
	cfg := &config.Config{}
	cfg.Database = config.Database{
		Driver:   config.DriverPostgres,
		Host:     "localhost",
		Database: "inventory database",
		Username: "sample user",
		Password: "quote' slash\\ fake=parameter",
		SslMode:  "disable",
	}
	dsn, err := setupDatabaseURL(cfg)
	require.NoError(t, err)
	parsed, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, uint16(5432), parsed.Port)
	require.Equal(t, cfg.Database.Database, parsed.Database)
	require.Equal(t, cfg.Database.Username, parsed.User)
	require.Equal(t, cfg.Database.Password, parsed.Password)
	cfg.Database.Port = "5433"
	dsn, err = setupDatabaseURL(cfg)
	require.NoError(t, err)
	parsed, err = pgx.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, uint16(5433), parsed.Port)
}

func TestSetupSQLiteDatabaseURL(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "sub dir", "db.sqlite")
	uri := (&url.URL{Scheme: "file", Path: db, RawQuery: "cache=shared&_fk=1"}).String()
	cfg := &config.Config{}
	cfg.Database = config.Database{Driver: config.DriverSqlite3, SqlitePath: uri}
	got, err := setupDatabaseURL(cfg)
	require.NoError(t, err)
	require.Equal(t, uri, got)
	info, err := os.Stat(filepath.Dir(db))
	require.NoError(t, err)
	require.True(t, info.IsDir())
	for _, dsn := range []string{":memory:", "file::memory:?cache=shared", "file:missing/memory?mode=memory"} {
		path, err := sqliteFilesystemPath(dsn)
		require.NoError(t, err)
		require.Empty(t, path)
	}
	path, err := sqliteFilesystemPath("file:relative%20dir/test.db?cache=shared")
	require.NoError(t, err)
	require.Equal(t, "relative dir/test.db", path)
}
