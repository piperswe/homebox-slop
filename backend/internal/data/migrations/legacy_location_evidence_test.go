package migrations_test

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const legacyLocationEvidenceTable = "_homebox_legacy_location_evidence"

// A legacy item had two independent FKs. Containment and explicit location
// must both survive a complete real Goose upgrade on either engine.
func TestLegacyChildLocationUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := legacyLocationDB(t, dialect)
			fixture := seedLegacyChildLocations(t, db)
			require.NoError(t, goose.Up(db, dialect))
			assertLegacyChildLocation(t, db, fixture.parent, fixture.room, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.child, fixture.parent, fixture.garage)
			assertLegacyChildLocation(t, db, fixture.same, fixture.parent, fixture.room)
			assertLegacyChildLocation(t, db, fixture.inherited, fixture.parent, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.nested, fixture.child, fixture.room)
			assertLegacyChildLocation(t, db, fixture.foreign, fixture.parent, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.foreignParent, fixture.otherParent, uuid.Nil)
			assertLocationEvidenceRemoved(t, db, dialect)
		})
	}
}

type legacyChildLocations struct {
	group, otherGroup, room, garage, otherRoom, parent, otherParent uuid.UUID
	child, same, inherited, nested, foreign, foreignParent          uuid.UUID
}

func legacyLocationDB(t *testing.T, dialect string) *sql.DB {
	t.Helper()
	var db *sql.DB
	prior := int64(20260322121200)
	if dialect == config.DriverPostgres {
		db = openMigrationPostgres(t)
		prior = 20260322121100
	} else {
		var err error
		db, err = sql.Open(dialect, "file:"+filepath.Join(t.TempDir(), "legacy-location.db")+"?_fk=1")
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
	}
	fs, err := migrations.Migrations(dialect)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(dialect))
	require.NoError(t, goose.UpTo(db, dialect, prior))
	return db
}

func seedLegacyChildLocations(t *testing.T, db *sql.DB) legacyChildLocations {
	t.Helper()
	fixture := legacyChildLocations{
		group: uuid.New(), otherGroup: uuid.New(), room: uuid.New(), garage: uuid.New(), otherRoom: uuid.New(), parent: uuid.New(), otherParent: uuid.New(),
		child: uuid.New(), same: uuid.New(), inherited: uuid.New(), nested: uuid.New(), foreign: uuid.New(), foreignParent: uuid.New(),
	}
	// The UTC RFC3339 form is deliberately used: SQLite migration 25
	// normalizes its representation but must not destroy the evidence.
	const stamp = "2026-01-01T01:02:03.123456Z"
	for _, id := range []uuid.UUID{fixture.group, fixture.otherGroup} {
		_, err := db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,$2,$2,'Fixture group','usd')`, id, stamp)
		require.NoError(t, err)
	}
	for _, row := range []struct {
		id, gid uuid.UUID
		name    string
	}{
		{fixture.room, fixture.group, "Home"}, {fixture.garage, fixture.group, "Detached garage"}, {fixture.otherRoom, fixture.otherGroup, "Other group"},
	} {
		_, err := db.Exec(`INSERT INTO locations(id,created_at,updated_at,name,group_locations) VALUES($1,$2,$2,$3,$4)`, row.id, stamp, row.name, row.gid)
		require.NoError(t, err)
	}
	for _, row := range []struct {
		id, gid          uuid.UUID
		parent, location any
	}{
		{fixture.parent, fixture.group, nil, fixture.room}, {fixture.otherParent, fixture.otherGroup, nil, fixture.otherRoom},
		{fixture.child, fixture.group, fixture.parent, fixture.garage}, {fixture.same, fixture.group, fixture.parent, fixture.room},
		{fixture.inherited, fixture.group, fixture.parent, nil}, {fixture.nested, fixture.group, fixture.child, fixture.room},
		{fixture.foreign, fixture.group, fixture.parent, fixture.otherRoom}, {fixture.foreignParent, fixture.group, fixture.otherParent, fixture.garage},
	} {
		_, err := db.Exec(`INSERT INTO items(id,created_at,updated_at,name,group_items,item_children,location_items) VALUES($1,$2,$2,'Fixture item',$3,$4,$5)`, row.id, stamp, row.gid, row.parent, row.location)
		require.NoError(t, err)
	}
	return fixture
}

func assertLegacyChildLocation(t *testing.T, db *sql.DB, id, parent, location uuid.UUID) {
	t.Helper()
	var gotParent, gotLocation uuid.NullUUID
	require.NoError(t, db.QueryRow(`SELECT entity_children,entity_location_entities FROM entities WHERE id=$1`, id).Scan(&gotParent, &gotLocation))
	require.Equal(t, parent != uuid.Nil, gotParent.Valid)
	require.Equal(t, parent, gotParent.UUID)
	require.Equal(t, location != uuid.Nil, gotLocation.Valid)
	require.Equal(t, location, gotLocation.UUID)
}

func assertLocationEvidenceRemoved(t *testing.T, db *sql.DB, dialect string) {
	t.Helper()
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=$1)`
	if dialect == config.DriverPostgres {
		query = `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1)`
	}
	require.NoError(t, db.QueryRow(query, legacyLocationEvidenceTable).Scan(&exists))
	require.False(t, exists)
}

func TestLegacyChildLocationDoesNotGuessOrOverwrite(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := legacyLocationDB(t, dialect)
			fixture := seedLegacyChildLocations(t, db)
			require.NoError(t, goose.UpTo(db, dialect, 20260821000000))
			// Existing newer explicit override and a changed containment or
			// updated item are not candidates for delayed evidence restoration.
			_, err := db.Exec(`UPDATE entities SET entity_location_entities=$1 WHERE id=$2`, fixture.room, fixture.child)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE entities SET entity_children=$1 WHERE id=$2`, fixture.child, fixture.same)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE entities SET updated_at=$1 WHERE id=$2`, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), fixture.nested)
			require.NoError(t, err)
			require.NoError(t, goose.Up(db, dialect))
			assertLegacyChildLocation(t, db, fixture.child, fixture.parent, fixture.room)
			assertLegacyChildLocation(t, db, fixture.same, fixture.child, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.nested, fixture.child, uuid.Nil)
			assertLocationEvidenceRemoved(t, db, dialect)
		})
		t.Run(dialect+"-already-upgraded", func(t *testing.T) {
			db := legacyLocationDB(t, dialect)
			fixture := seedLegacyChildLocations(t, db)
			require.NoError(t, goose.UpTo(db, dialect, 20260821000000))
			// Simulate a database upgraded by the original historical code.
			_, err := db.Exec(`DROP TABLE IF EXISTS ` + legacyLocationEvidenceTable)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE entities SET entity_location_entities=$1 WHERE id=$2`, fixture.room, fixture.same)
			require.NoError(t, err)
			require.NoError(t, goose.Up(db, dialect))
			assertLegacyChildLocation(t, db, fixture.child, fixture.parent, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.same, fixture.parent, fixture.room)
			assertLocationEvidenceRemoved(t, db, dialect)
		})
	}
}

// Even if neither pending override is cyclic by itself, applying both must not
// form a loop after the two original locations were moved into the children.
func TestLegacyChildLocationAvoidsCombinedPlacementLoop(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := legacyLocationDB(t, dialect)
			fixture := seedLegacyChildLocations(t, db)
			secondLocation, secondChild := uuid.New(), uuid.New()
			stamp := time.Date(2026, 1, 1, 1, 2, 3, 0, time.UTC)
			_, err := db.Exec(`INSERT INTO locations(id,created_at,updated_at,name,group_locations) VALUES($1,$2,$2,'Fixtures shelf',$3)`, secondLocation, stamp, fixture.group)
			require.NoError(t, err)
			_, err = db.Exec(`INSERT INTO items(id,created_at,updated_at,name,group_items,item_children,location_items) VALUES($1,$2,$2,'Second child',$3,$4,$5)`, secondChild, stamp, fixture.group, fixture.parent, secondLocation)
			require.NoError(t, err)
			require.NoError(t, goose.UpTo(db, dialect, 20260821000000))
			_, err = db.Exec(`UPDATE entities SET entity_children=$1 WHERE id=$2`, secondChild, fixture.garage)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE entities SET entity_children=$1 WHERE id=$2`, fixture.child, secondLocation)
			require.NoError(t, err)
			require.NoError(t, goose.Up(db, dialect))
			assertLegacyChildLocation(t, db, fixture.child, fixture.parent, uuid.Nil)
			assertLegacyChildLocation(t, db, secondChild, fixture.parent, uuid.Nil)
			assertLegacyChildLocation(t, db, fixture.same, fixture.parent, fixture.room)
			assertLocationEvidenceRemoved(t, db, dialect)
		})
	}
}
