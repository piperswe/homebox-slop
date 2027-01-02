package migrations_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSearchRevisionsMigration(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := openMigrationDB(t, dialect)
			useMigrations(t, dialect)
			require.NoError(t, goose.UpTo(db, dialect, 20261231000057))
			gid, item := insertMigrationItem(t, db, "Existing camera")
			other, otherItem := insertMigrationItem(t, db, "Other camera")
			require.NoError(t, goose.UpTo(db, dialect, 20261231000058))
			ctx := t.Context()
			revision := func(id uuid.UUID) int64 {
				t.Helper()
				var n int64
				require.NoError(t, db.QueryRowContext(ctx, "SELECT revision FROM search_revisions WHERE group_id=$1", id).Scan(&n))
				return n
			}
			require.Zero(t, revision(gid), "existing collections are seeded")
			require.Zero(t, revision(other))
			exec := func(query string, args ...any) {
				t.Helper()
				_, err := db.ExecContext(ctx, query, args...)
				require.NoError(t, err)
			}
			check := func(gChanged, otherChanged bool, query string, args ...any) {
				t.Helper()
				before, beforeOther := revision(gid), revision(other)
				exec(query, args...)
				if gChanged {
					require.Greater(t, revision(gid), before)
				} else {
					require.Equal(t, before, revision(gid))
				}
				if otherChanged {
					require.Greater(t, revision(other), beforeOther)
				} else {
					require.Equal(t, beforeOther, revision(other))
				}
			}
			check(true, false, "UPDATE entities SET name='Renamed camera' WHERE id=$1", item)
			field := uuid.New()
			check(true, false, `INSERT INTO entity_fields(id, created_at, updated_at, name, type, text_value, number_value, boolean_value, time_value, entity_fields)
 VALUES($1,$2,$2,'Color','text','Silver',0,FALSE,$2,$3)`, field, time.Now(), item)
			check(true, false, "UPDATE entity_fields SET text_value='Blue' WHERE id=$1", field)
			check(true, true, "UPDATE entity_fields SET entity_fields=$1 WHERE id=$2", otherItem, field)
			check(false, true, "DELETE FROM entity_fields WHERE id=$1", field)
			tag := uuid.New()
			check(true, false, "INSERT INTO tags(id, created_at, updated_at, name, group_tags) VALUES($1,$2,$2,'Photo',$3)", tag, time.Now(), gid)
			check(true, false, "INSERT INTO tag_entities(tag_id, entity_id) VALUES($1,$2)", tag, item)
			check(true, false, "UPDATE tags SET name='Imaging' WHERE id=$1", tag)
			check(true, false, "DELETE FROM tag_entities WHERE tag_id=$1 AND entity_id=$2", tag, item)
			check(true, true, "UPDATE entities SET group_entities=$1 WHERE id=$2", other, item)
			check(false, true, "DELETE FROM entities WHERE id=$1", item)
			before := revision(gid)
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			_, err = tx.ExecContext(ctx, "UPDATE tags SET name='Rolled back' WHERE id=$1", tag)
			require.NoError(t, err)
			require.NoError(t, tx.Rollback())
			require.Equal(t, before, revision(gid))
			check(true, false, "DELETE FROM groups WHERE id=$1", gid)
			check(true, false, "INSERT INTO groups(id, created_at, updated_at, name) VALUES($1,$2,$2,'Recreated')", gid, time.Now())
			if dialect == config.DriverPostgres {
				check(true, true, "TRUNCATE entity_fields")
			}
			require.NoError(t, goose.Down(db, dialect))
			_, err = db.ExecContext(ctx, "SELECT revision FROM search_revisions")
			require.Error(t, err)
			require.NoError(t, goose.UpTo(db, dialect, 20261231000058))
			check(true, false, "UPDATE groups SET name='Reapplied' WHERE id=$1", gid)
		})
	}
}

func TestSearchRevisionsConcurrentOwnerMovePostgres(t *testing.T) {
	db := openMigrationPostgres(t)
	useMigrations(t, config.DriverPostgres)
	require.NoError(t, goose.UpTo(db, config.DriverPostgres, 20261231000058))
	gid, item := insertMigrationItem(t, db, "Moving camera")
	other, _ := insertMigrationItem(t, db, "Destination camera")
	ctx := t.Context()
	field := uuid.New()
	_, err := db.ExecContext(ctx, `INSERT INTO entity_fields(id, created_at, updated_at, name, type, text_value, number_value, boolean_value, time_value, entity_fields)
 VALUES($1,$2,$2,'Color','text','Silver',0,FALSE,$2,$3)`, field, time.Now(), item)
	require.NoError(t, err)
	move, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = move.Rollback() }()
	_, err = move.ExecContext(ctx, "UPDATE entities SET group_entities=$1 WHERE id=$2", other, item)
	require.NoError(t, err)
	edit, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = edit.Rollback() }()
	done := make(chan error, 1)
	go func() {
		_, err := edit.ExecContext(ctx, "UPDATE entity_fields SET text_value='Concurrent blue' WHERE id=$1 /* search revision move regression */", field)
		done <- err
	}()
	// Wait for the writer to reach its trigger while the move is uncommitted.
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
 WHERE query LIKE '%search revision move regression%' AND wait_event_type='Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, move.Commit())
	require.NoError(t, <-done)
	readRevision := func(id uuid.UUID) int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT revision FROM search_revisions WHERE group_id=$1", id).Scan(&n))
		return n
	}
	before, beforeOld := readRevision(other), readRevision(gid)
	require.NoError(t, edit.Commit())
	require.Greater(t, readRevision(other), before, "the field edit must invalidate its post-move owner")
	require.Equal(t, beforeOld, readRevision(gid))
}
