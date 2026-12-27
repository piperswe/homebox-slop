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

func TestMergeValuesTransferredUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			// PostgreSQL received migration 27; SQLite was already at 26.
			var db *sql.DB
			previous := int64(20261231000026)
			if dialect == config.DriverPostgres {
				previous = 20261231000027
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
			require.NoError(t, goose.UpTo(db, dialect, previous))

			ctx := context.Background()
			groupID, typID, itemID := uuid.New(), uuid.New(), uuid.New()
			now := time.Now()
			_, err = db.ExecContext(ctx, "INSERT INTO groups (id, created_at, updated_at, name) VALUES ($1, $2, $2, 'Fixture group')", groupID, now)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, "INSERT INTO entity_types (id, created_at, updated_at, name, group_entity_types) VALUES ($1, $2, $2, 'Fixture type', $3)", typID, now, groupID)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, `INSERT INTO entities (id, created_at, updated_at, name, group_entities, entity_type_entities, purchase_price, archived)
				 VALUES ($1, $2, $2, 'Legacy archived item', $3, $4, 19.25, TRUE)`, itemID, now, groupID, typID)
			require.NoError(t, err)

			require.NoError(t, goose.Up(db, dialect))
			var transferred, archived bool
			var price float64
			const selected = "SELECT merge_values_transferred, archived, purchase_price FROM entities WHERE id = $1"
			require.NoError(t, db.QueryRowContext(ctx, selected, itemID).Scan(&transferred, &archived, &price))
			require.False(t, transferred, "historical archived purchases must not be silently excluded")
			require.True(t, archived)
			require.InDelta(t, 19.25, price, 0.000001)
			_, err = db.ExecContext(ctx, "UPDATE entities SET merge_values_transferred = TRUE WHERE id = $1", itemID)
			require.NoError(t, err)
			require.NoError(t, db.QueryRowContext(ctx, selected, itemID).Scan(&transferred, &archived, &price))
			require.True(t, transferred)
			require.True(t, archived)
			require.InDelta(t, 19.25, price, 0.000001)
		})
	}
}
