package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestLegacyNotifiersSkipRemovedMembers(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			member, err := f.repos.Users.Create(sc, repo.UserCreate{Name: "Former member", Email: "member@example.test", DefaultGroupID: sc.GID})
			require.NoError(t, err)
			var mu sync.Mutex
			var paths []string
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
			}))
			defer sink.Close()
			add := func(uid uuid.UUID, name string, active bool) repo.NotifierOut {
				t.Helper()
				n, err := f.repos.Notifiers.Create(sc, sc.GID, uid, repo.NotifierCreate{
					Name: name, IsActive: active, URL: "generic+" + sink.URL + "/" + name,
				})
				require.NoError(t, err)
				return n
			}
			owner := add(sc.UID, "owner", true)
			stale := add(member.ID, "member", true)
			add(sc.UID, "inactive", false)
			_, err = f.repos.Groups.RemoveMember(sc, sc.GID, member.ID, sc.UID)
			require.NoError(t, err)
			_, err = f.repos.Notifiers.Update(sc, member.ID, stale.ID, repo.NotifierUpdate{
				Name: "Must remain unchanged", IsActive: false, URL: new("generic+" + sink.URL + "/changed"),
			})
			require.True(t, ent.IsNotFound(err), "%v", err)

			collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
			require.NoError(t, err)
			collection, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
				Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
			})
			require.NoError(t, err)
			today, _, err := legacyReminderDays(collection.Garage, usageTestNow)
			require.NoError(t, err)
			_, err = f.repos.MaintEntry.Create(sc, sc.GID, item.ID, repo.MaintenanceEntryCreate{Name: "Due work", ScheduledDate: today})
			require.NoError(t, err)
			background := f.svc.BackgroundService
			background.notifierConfig = &config.NotifierConf{}
			require.NoError(t, background.sendLegacyNotifiers(sc, collection, usageTestNow))
			mu.Lock()
			received := append([]string(nil), paths...)
			mu.Unlock()
			require.Equal(t, []string{"/owner"}, received)

			appointmentScheduleFixture(t, f, sc, item.ID, false)
			var garageDestinations []uuid.UUID
			err = background.sweepGarageReminders(sc, func() time.Time { return usageTestNow }, func(_ context.Context, d reminders.Dispatch) reminders.Result {
				garageDestinations = append(garageDestinations, d.Scope.DestinationID)
				return reminders.Accepted
			}, true)
			require.NoError(t, err)
			require.Equal(t, []uuid.UUID{owner.ID}, garageDestinations)
			store := f.repos.Garage.ReminderStore(false)
			scope := reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: stale.ID}
			allowed, err := store.CanSend(sc, scope)
			require.NoError(t, err)
			require.False(t, allowed)

			require.NoError(t, f.client.UserGroup.Create().SetGroupID(sc.GID).SetUserID(member.ID).Exec(sc))
			active, err := f.repos.Notifiers.GetActiveByGroup(sc, sc.GID)
			require.NoError(t, err)
			activeURLs := make(map[uuid.UUID]string, len(active))
			for _, destination := range active {
				activeURLs[destination.ID] = destination.URL
				if destination.ID == stale.ID {
					require.Equal(t, stale.Name, destination.Name)
					require.True(t, destination.IsActive)
				}
			}
			require.Equal(t, map[uuid.UUID]string{owner.ID: owner.URL, stale.ID: stale.URL}, activeURLs)
			allowed, err = store.CanSend(sc, scope)
			require.NoError(t, err)
			require.True(t, allowed)
		})
	}
}
