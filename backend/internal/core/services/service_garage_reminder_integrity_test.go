package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageReminderIntegrity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("first suppression", func(t *testing.T) { checkFirstSuppression(t, f) })
			t.Run("failed startup pass", func(t *testing.T) { checkFailedReminderRun(t, f) })
			t.Run("evaluation generations", func(t *testing.T) { checkReminderRunGenerations(t, f) })
			t.Run("collection warranty calendar", func(t *testing.T) { checkCollectionWarrantyCalendar(t, f) })
		})
	}
}

func checkFirstSuppression(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	appointmentScheduleFixture(t, f, sc, item.ID, false)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	destination, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "First suppression fixture", URL: "local-suppression-stub", IsActive: true,
	})
	require.NoError(t, err)
	store := f.repos.Garage.ReminderStore(false)
	page, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Len(t, page[0].Notices, 1)
	selector := page[0].Notices[0].Selector
	scope := reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: destination.ID}
	claim, err := store.Claim(sc, scope, selector, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, claim.Token)
	require.NoError(t, store.Resolve(sc, scope, claim, reminders.Suppressed, usageTestNow))
	later := usageTestNow.Add(11 * time.Minute)
	require.NoError(t, store.ExpireInterrupted(sc, sc.GID, later))
	status, err := store.Status(sc, sc.GID)
	require.NoError(t, err)
	require.Zero(t, status.Uncertain)
	resumed, err := store.Claim(sc, scope, selector, later)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, resumed.Token)
	row, err := f.client.GarageDelivery.Query().Where(garagedelivery.DestinationID(destination.ID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, 1, row.Attempts)
}

func checkFailedReminderRun(t *testing.T, f garageFixture) {
	t.Helper()
	sc, _ := usageFixture(t, f)
	store := f.repos.Garage.ReminderStore(false)
	run, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Nil(t, run)
	// A new collection has no run state until the first successful calendar pass.
	now := usageTestNow
	require.NoError(t, store.RecordRun(sc, sc.GID, 0, now, now.AddDate(0, 0, 1), false))
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, run)
	generation := run.DesiredGeneration
	require.NoError(t, store.RecordRun(sc, sc.GID, generation, now.Add(time.Minute), time.Time{}, true))
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Nil(t, run.NextCalendarAt)
	require.NotNil(t, run.LastFailureAt)
	require.NotNil(t, run.LastEvaluatedAt)
	require.True(t, now.Equal(*run.LastEvaluatedAt))

	// A stale concurrent failure must not invalidate a newer completed pass.
	require.NoError(t, store.RecordRun(sc, sc.GID, generation, now.Add(2*time.Minute), now.AddDate(0, 0, 1), false))
	require.NoError(t, store.RecordRun(sc, sc.GID, generation, now.Add(time.Minute), time.Time{}, true))
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, run.NextCalendarAt)
}

func checkReminderRunGenerations(t *testing.T, f garageFixture) {
	t.Helper()
	sc, _ := usageFixture(t, f)
	store := f.repos.Garage.ReminderStore(false)
	now := usageTestNow
	tomorrow := now.AddDate(0, 0, 1)

	require.NoError(t, store.RecordRun(sc, sc.GID, 5, now, tomorrow, false))
	state, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.EqualValues(t, 5, state.EvaluatedGeneration)
	require.EqualValues(t, 5, state.DesiredGeneration)
	require.NotNil(t, state.NextCalendarAt)

	require.NoError(t, f.client.GarageReminderRun.UpdateOneID(state.ID).SetDesiredGeneration(7).Exec(sc))
	require.NoError(t, store.RecordRun(sc, sc.GID, 6, now.Add(time.Minute), time.Time{}, false))
	require.NoError(t, store.RecordRun(sc, sc.GID, 5, now.Add(2*time.Minute), tomorrow, false))
	require.NoError(t, store.RecordRun(sc, sc.GID, 7, now.Add(3*time.Minute), tomorrow, true))
	state, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.EqualValues(t, 6, state.EvaluatedGeneration)
	require.Nil(t, state.NextCalendarAt)
	require.NotNil(t, state.LastEvaluatedAt)
	require.True(t, now.Add(time.Minute).Equal(*state.LastEvaluatedAt))
	require.NotNil(t, state.LastFailureAt)

	other, _ := usageFixture(t, f)
	require.NoError(t, store.RecordRun(other, other.GID, 7, now, tomorrow, true))
	state, err = store.RunState(other, other.GID)
	require.NoError(t, err)
	require.Zero(t, state.EvaluatedGeneration)
	require.Nil(t, state.LastEvaluatedAt)
	require.Nil(t, state.NextCalendarAt)
	require.NotNil(t, state.LastFailureAt)
}

func checkCollectionWarrantyCalendar(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	collection, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{TimeZone: new("America/Chicago")},
	})
	require.NoError(t, err)
	now := time.Date(2026, 12, 26, 2, 0, 0, 0, time.UTC)
	today, expiring, err := legacyReminderDays(collection.Garage, now)
	require.NoError(t, err)
	require.Equal(t, "2026-12-25", today.String())
	require.Equal(t, "2027-01-24", expiring.String())
	expiry := types.DateFromString("2027-01-25")
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, repo.EntityUpdate{ID: item.ID, Name: item.Name, Quantity: 1,
		EntityTypeID: item.EntityType.ID, NotifyWarrantyExpiration: true, WarrantyExpires: expiry,
	})
	require.NoError(t, err)
	before, err := f.svc.Garage.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	require.False(t, before.Legacy.Quiet)
	after, err := f.svc.Garage.GarageOwnership(sc, item.ID, now.Add(4*time.Hour))
	require.NoError(t, err)
	require.True(t, after.Legacy.Quiet)
}
