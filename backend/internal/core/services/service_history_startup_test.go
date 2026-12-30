package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const startupFixturePassword = "fixture long startup password"

func registeredCollection(t *testing.T, f garageFixture, name string) Context {
	t.Helper()
	owner, err := f.svc.User.RegisterUser(t.Context(), UserRegistration{
		Email: uuid.NewString() + "@example.test", Name: name, Password: startupFixturePassword,
	})
	require.NoError(t, err)
	return Context{Context: t.Context(), GID: owner.DefaultGroupID, UID: owner.ID, User: &owner}
}

func collectionHistory(t *testing.T, f garageFixture, gid uuid.UUID) []*ent.ItemHistory {
	t.Helper()
	rows, err := f.client.ItemHistory.Query().Where(itemhistory.GroupID(gid)).All(t.Context())
	require.NoError(t, err)
	return rows
}

// A newly registered collection has no history and stays restorable across a
// restart. Once a starter location is edited it has history and is not.
func TestStartupLeavesNewCollectionRestorable(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			source, _ := usageFixture(t, f)
			raw := exportReminderFixture(t, f, source)

			dest := registeredCollection(t, f, "Restore target")
			seeds, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dest.GID))).All(dest)
			require.NoError(t, err)
			require.Len(t, seeds, len(defaultLocations()))
			assert.Empty(t, collectionHistory(t, f, dest.GID), "starter rows are not anyone's change")

			// Startup, twice: starter locations keep asset ID 0 and no history.
			for range 2 {
				assigned, err := f.svc.Entities.EnsureAssetIDsAtStartup(t.Context())
				require.NoError(t, err)
				assert.NotContains(t, assigned, dest.GID)
			}
			withID, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dest.GID)), entity.AssetIDNEQ(0)).Count(dest)
			require.NoError(t, err)
			assert.Zero(t, withID)
			assert.Empty(t, collectionHistory(t, f, dest.GID))
			pristine, err := f.repos.Groups.IsPristineSeed(dest, dest.GID)
			require.NoError(t, err)
			assert.True(t, pristine)
			ready, err := f.svc.Exports.IsGroupReadyForImport(dest, dest.GID)
			require.NoError(t, err)
			require.True(t, ready)

			job := importReminderFixture(t, f, dest, raw)
			require.Equal(t, "completed", job.Status, job.Error)

			// A second collection, where a starter location is edited: the
			// edit is recorded, and the collection can no longer be replaced.
			edited := registeredCollection(t, f, "Edited target")
			editCtx := SetUserCtx(edited.Context, edited.User, "")
			kitchen, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(edited.GID)), entity.Name("Kitchen")).Only(edited)
			require.NoError(t, err)
			current, err := f.repos.Entities.GetOneByGroup(editCtx, edited.GID, kitchen.ID)
			require.NoError(t, err)
			update, err := current.AsUpdate()
			require.NoError(t, err)
			update.Description = "Ground floor"
			_, err = f.repos.Entities.UpdateContainer(editCtx, edited.GID, kitchen.ID, update)
			require.NoError(t, err)
			rows := collectionHistory(t, f, edited.GID)
			require.Len(t, rows, 1)
			assert.Equal(t, "description", rows[0].Field)
			assert.Equal(t, repo.ActorUser, rows[0].ActorKind)
			assert.Equal(t, "Edited target", rows[0].ActorLabel)
			pristine, err = f.repos.Groups.IsPristineSeed(edited, edited.GID)
			require.NoError(t, err)
			assert.False(t, pristine)
			job = importReminderFixture(t, f, edited, raw)
			require.Equal(t, "failed", job.Status)
		})
	}
}

// Outside a pristine collection, startup allocates each missing asset ID once
// and records it as the system's change.
func TestStartupAssetIDsRecordedOnceAsSystem(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	sc := registeredCollection(t, f, "Startup collection")
	itemType, err := f.repos.EntityTypes.GetDefault(sc, sc.GID, false)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(repo.WithoutHistory(sc), sc.GID, repo.EntityCreate{Name: "Unnumbered drill", EntityTypeID: itemType.ID})
	require.NoError(t, err)
	require.Zero(t, int64(item.AssetID))
	total, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(sc.GID))).Count(sc)
	require.NoError(t, err)

	// The caller's own actor is not used: this is housekeeping.
	asUser := SetUserCtx(t.Context(), sc.User, "")
	assigned, err := f.svc.Entities.EnsureAssetIDsAtStartup(asUser)
	require.NoError(t, err)
	assert.Equal(t, total, assigned[sc.GID])
	rows := collectionHistory(t, f, sc.GID)
	require.Len(t, rows, total, "one row per allocated ID")
	seen := map[uuid.UUID]bool{}
	for _, row := range rows {
		assert.Equal(t, "assetId", row.Field)
		assert.Equal(t, repo.ActorSystem, row.ActorKind)
		assert.Equal(t, repo.OriginSystem, row.ActorOrigin)
		assert.Nil(t, row.ActorUserID)
		assert.JSONEq(t, `"0"`, row.OldValue)
		seen[row.EntityID] = true
	}
	assert.Len(t, seen, total)
	assert.True(t, seen[item.ID])

	assigned, err = f.svc.Entities.EnsureAssetIDsAtStartup(asUser)
	require.NoError(t, err)
	assert.Empty(t, assigned)
	assert.Len(t, collectionHistory(t, f, sc.GID), total, "a second startup records nothing")
}
