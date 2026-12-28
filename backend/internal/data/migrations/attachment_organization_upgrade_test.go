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

func TestAttachmentOrganizationMigration(t *testing.T) {
	for _, engine := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(engine, func(t *testing.T) {
			var db *sql.DB
			if engine == config.DriverPostgres {
				db = openMigrationPostgres(t)
			} else {
				var err error
				db, err = sql.Open("sqlite3", "file:attachment-organization-upgrade?mode=memory&cache=shared&_pragma=foreign_keys(1)")
				require.NoError(t, err)
				db.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = db.Close() })
			}
			fsys, err := migrations.Migrations(engine)
			require.NoError(t, err)
			goose.SetBaseFS(fsys)
			require.NoError(t, goose.SetDialect(engine))
			const previous = 20261231000031
			require.NoError(t, goose.UpTo(db, engine, previous))
			fileID, blankID := uuid.New(), uuid.New()
			_, err = db.Exec(`INSERT INTO attachments (id, created_at, updated_at, type, title, path, mime_type)
				VALUES ($1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'photo', 'Original.HEIC', 'fixture', 'image/heic')`, fileID)
			require.NoError(t, err)
			_, err = db.Exec(`INSERT INTO attachments (id, created_at, updated_at, type, title, path, mime_type)
				VALUES ($1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'photo', '', 'blank-fixture', 'image/heic')`, blankID)
			require.NoError(t, err)
			require.NoError(t, goose.Up(db, engine))
			var legacy, filename sql.NullString
			var defaultTitle bool
			require.NoError(t, db.QueryRow(`SELECT legacy_filename, filename, title_is_default FROM attachments WHERE id = $1`, fileID).
				Scan(&legacy, &filename, &defaultTitle))
			require.Equal(t, sql.NullString{String: "Original.HEIC", Valid: true}, legacy)
			require.False(t, filename.Valid)
			require.NoError(t, db.QueryRow(`SELECT legacy_filename FROM attachments WHERE id = $1`, blankID).Scan(&legacy))
			require.False(t, legacy.Valid)
			require.False(t, defaultTitle)
			require.NoError(t, goose.DownTo(db, engine, previous))
			var title string
			require.NoError(t, db.QueryRow(`SELECT title FROM attachments WHERE id = $1`, fileID).Scan(&title))
			require.Equal(t, "Original.HEIC", title)
		})
	}
}
