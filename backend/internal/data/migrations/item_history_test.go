package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const itemHistoryMigration = int64(20261231000050)

func insertMigrationHistory(t *testing.T, db *sql.DB, groupID, itemID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.ExecContext(context.Background(), `INSERT INTO item_histories (id, created_at, updated_at, group_id, entity_id, change_set, actor_kind, kind)
		VALUES ($1, $2, $2, $3, $4, $5, 'system', 'created')`, id, time.Now(), groupID, itemID, uuid.New())
	require.NoError(t, err)
	return id
}

func countHistory(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(context.Background(), "SELECT count(*) FROM item_histories").Scan(&n))
	return n
}

// TestItemHistoryMigration covers an upgrade of a database that already holds
// items, and a fresh install, on both dialects.
func TestItemHistoryMigration(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect+"/upgrade", func(t *testing.T) {
			ctx := context.Background()
			db := openMigrationDB(t, dialect)
			useMigrations(t, dialect)
			require.NoError(t, goose.UpTo(db, dialect, entityAIFields))
			groupID, itemID := insertMigrationItem(t, db, "Existing item")
			require.NoError(t, goose.UpTo(db, dialect, itemHistoryMigration))

			// Existing items start with no history.
			require.Zero(t, countHistory(t, db))
			id := insertMigrationHistory(t, db, groupID, itemID)

			// Columns left out of the insert take their defaults.
			var origin, field, oldValue, newValue, label, refLabel, basis, source string
			var imported bool
			var actorUser, run, attempt, ref sql.NullString
			require.NoError(t, db.QueryRowContext(ctx, `SELECT actor_origin, field, old_value, new_value, actor_label, ref_label, basis, source, imported,
				actor_user_id, run_id, attempt_id, ref_id FROM item_histories WHERE id = $1`, id).
				Scan(&origin, &field, &oldValue, &newValue, &label, &refLabel, &basis, &source, &imported, &actorUser, &run, &attempt, &ref))
			require.Equal(t, "system", origin)
			require.Equal(t, "null", oldValue)
			require.Equal(t, "null", newValue)
			require.Empty(t, field+label+refLabel+basis+source)
			require.False(t, imported)
			require.False(t, actorUser.Valid || run.Valid || attempt.Valid || ref.Valid)

			// The actor's user ID is not a foreign key: a user that no longer
			// exists, or never existed here, is accepted.
			_, err := db.ExecContext(ctx, `INSERT INTO item_histories (id, created_at, updated_at, group_id, entity_id, change_set, actor_kind, kind, actor_user_id)
				VALUES ($1, $2, $2, $3, $4, $5, 'user', 'field', $6)`, uuid.New(), time.Now(), groupID, itemID, uuid.New(), uuid.New())
			require.NoError(t, err)

			// A row for an item that does not exist is refused.
			_, err = db.ExecContext(ctx, `INSERT INTO item_histories (id, created_at, updated_at, group_id, entity_id, change_set, actor_kind, kind)
				VALUES ($1, $2, $2, $3, $4, $5, 'system', 'created')`, uuid.New(), time.Now(), groupID, uuid.New(), uuid.New())
			require.Error(t, err)

			// History is deleted with its item.
			_, err = db.ExecContext(ctx, "DELETE FROM entities WHERE id = $1", itemID)
			require.NoError(t, err)
			require.Zero(t, countHistory(t, db))

			// Down removes the table and leaves items alone; Up applies again.
			_, otherItem := insertMigrationItem(t, db, "Kept item")
			require.NoError(t, goose.Down(db, dialect))
			_, err = db.ExecContext(ctx, "SELECT count(*) FROM item_histories")
			require.Error(t, err)
			var name string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT name FROM entities WHERE id = $1", otherItem).Scan(&name))
			require.Equal(t, "Kept item", name)
			require.NoError(t, goose.UpTo(db, dialect, itemHistoryMigration))
			require.Zero(t, countHistory(t, db))
		})
		t.Run(dialect+"/fresh", func(t *testing.T) {
			ctx := context.Background()
			db := openMigrationDB(t, dialect)
			useMigrations(t, dialect)
			require.NoError(t, goose.UpTo(db, dialect, itemHistoryMigration))
			groupID, itemID := insertMigrationItem(t, db, "New item")
			insertMigrationHistory(t, db, groupID, itemID)
			require.Equal(t, 1, countHistory(t, db))

			_, err := db.ExecContext(ctx, "DELETE FROM entities WHERE id = $1", itemID)
			require.NoError(t, err)
			require.Zero(t, countHistory(t, db))
		})
	}
}
