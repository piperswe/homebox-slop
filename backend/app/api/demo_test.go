package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func newDemoSeedTestApp(t *testing.T) *app {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "demo.sqlite") +
		"?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite"
	a, _ := newAuthTestAppWithSQLite(t, dsn)
	files, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	migration, err := fs.ReadFile(files, "sqlite3/20261231000034_demo_inventory_seed.sql")
	require.NoError(t, err)
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")
	_, err = a.db.Sql().ExecContext(t.Context(), up)
	require.NoError(t, err)
	return a
}

func registerUnseededDemo(t *testing.T, a *app) repo.UserOut {
	t.Helper()
	out, err := a.services.User.RegisterUser(t.Context(), services.UserRegistration{
		Email: demoUserEmail, Name: "Demo", Password: "existing-demo-password",
	})
	require.NoError(t, err)
	return out
}

func demoItems(t *testing.T, a *app, gid uuid.UUID) map[string]repo.EntityOut {
	t.Helper()
	all, err := a.repos.Entities.GetAll(t.Context(), gid)
	require.NoError(t, err)
	items := make(map[string]repo.EntityOut)
	for _, item := range all {
		if item.EntityType != nil && !item.EntityType.IsLocation {
			require.NotContains(t, items, item.Name, "duplicate seed item")
			items[item.Name] = item
		}
	}
	return items
}

func TestSetupDemoRecoversPreexistingAccountWithoutCreatingSession(t *testing.T) {
	a := newDemoSeedTestApp(t)
	demo := registerUnseededDemo(t, a)
	require.Empty(t, demoItems(t, a, demo.DefaultGroupID))
	require.NoError(t, a.SetupDemo())
	items := demoItems(t, a, demo.DefaultGroupID)
	require.Len(t, items, 6)
	sessionCount, err := a.db.User.Query().Where(user.ID(demo.ID)).QueryAuthTokens().Count(t.Context())
	require.NoError(t, err)
	require.Zero(t, sessionCount)

	deleted := items["Zooz Motion Sensor"]
	require.NotEqual(t, uuid.Nil, deleted.ID)
	require.NoError(t, a.db.Entity.DeleteOneID(deleted.ID).Exec(repo.FixtureCtx(t.Context())))
	require.NoError(t, a.SetupDemo())
	items = demoItems(t, a, demo.DefaultGroupID)
	require.Len(t, items, 5)
	require.NotContains(t, items, "Zooz Motion Sensor")
}

func TestSetupDemoPreservesEditedAndPartiallyImportedFixtures(t *testing.T) {
	ctx := t.Context()
	a := newDemoSeedTestApp(t)
	demo := registerUnseededDemo(t, a)
	gid := demo.DefaultGroupID
	var fixtures reporting.IOSheet
	require.NoError(t, fixtures.Read(strings.NewReader(demoInventoryCSV)))
	location := func(name string) repo.EntityOut {
		locations, err := a.repos.Entities.GetAll(ctx, gid)
		require.NoError(t, err)
		for _, location := range locations {
			if location.Name == name && location.EntityType != nil && location.EntityType.IsLocation {
				return location
			}
		}
		out, err := a.repos.Entities.CreateContainer(ctx, gid, repo.EntityCreate{Name: name, Quantity: 1})
		require.NoError(t, err)
		return out
	}
	relayFixture, motionFixture := fixtures.Rows[0], fixtures.Rows[1]
	relay, err := a.repos.Entities.Create(ctx, gid, repo.EntityCreate{
		Name: relayFixture.Name, Description: relayFixture.Description, ParentID: location(relayFixture.Location[0]).ID, Quantity: 1,
	})
	require.NoError(t, err)
	require.NoError(t, a.db.Entity.UpdateOneID(relay.ID).SetManufacturer("Zooz").SetModelNumber("ZEN15").SetNotes("Retained note").Exec(repo.FixtureCtx(ctx)))
	motion, err := a.repos.Entities.Create(ctx, gid, repo.EntityCreate{
		Name: motionFixture.Name, Description: motionFixture.Description, ParentID: location(motionFixture.Location[0]).ID, Quantity: 1,
	})
	require.NoError(t, err)
	_, err = a.repos.Entities.Create(ctx, gid, repo.EntityCreate{Name: "Unrelated sample", Quantity: 1, ImportRef: "demo-fixture"})
	require.NoError(t, err)

	require.NoError(t, a.SetupDemo())
	items := demoItems(t, a, gid)
	require.Len(t, items, 7)
	require.Equal(t, relay.ID, items[relay.Name].ID)
	require.Equal(t, "ZEN15", items[relay.Name].ModelNumber)
	require.Equal(t, "Retained note", items[relay.Name].Notes)
	require.Equal(t, motion.ID, items[motion.Name].ID)
	require.Empty(t, items[motion.Name].ModelNumber)
	require.Equal(t, "ZEN15", items[fixtures.Rows[2].Name].ModelNumber)
	require.Equal(t, "demo-fixture", items["Unrelated sample"].ImportRef)
}

func TestSetupDemoRetriesAfterMarkerWriteFails(t *testing.T) {
	ctx := t.Context()
	a := newDemoSeedTestApp(t)
	demo, err := a.demoUser(ctx)
	require.NoError(t, err)
	extra, err := a.repos.Groups.GroupCreate(ctx, "Another owned collection", demo.ID)
	require.NoError(t, err)
	_, err = a.db.Sql().ExecContext(ctx, `CREATE TRIGGER block_demo_marker BEFORE UPDATE ON demo_inventory_seeds
		BEGIN SELECT RAISE(ABORT, 'fixture marker failure'); END;`)
	require.NoError(t, err)
	require.ErrorContains(t, a.SetupDemo(), "fixture marker failure")
	require.Empty(t, demoItems(t, a, demo.DefaultGroupID))
	_, err = a.db.Sql().ExecContext(ctx, "DROP TRIGGER block_demo_marker")
	require.NoError(t, err)
	require.NoError(t, a.SetupDemo())
	require.Len(t, demoItems(t, a, demo.DefaultGroupID), 6)
	require.Empty(t, demoItems(t, a, extra.ID))
}

func TestSetupDemoConcurrentStartupsSeedOnce(t *testing.T) {
	a := newDemoSeedTestApp(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- a.SetupDemo()
		}()
	}
	close(start)
	for range 2 {
		require.NoError(t, <-results)
	}
	u, err := a.repos.Users.GetOneEmail(t.Context(), demoUserEmail)
	require.NoError(t, err)
	require.Len(t, demoItems(t, a, u.DefaultGroupID), 6)
	count, err := a.db.Entity.Query().Where(entity.Name("Smart Rocker Light Dimmer")).Count(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, count)
}
