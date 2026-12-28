package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func notifierMember(t *testing.T, f garageFixture, owner Context) repo.UserOut {
	t.Helper()
	member, err := f.repos.Users.Create(owner.Context, repo.UserCreate{
		Name: "Fixture member", Email: uuid.NewString() + "@example.test", DefaultGroupID: owner.GID,
	})
	require.NoError(t, err)
	return member
}

func TestNotifierRevocationDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			owner, item := usageFixture(t, f)
			member := notifierMember(t, f, owner)
			other, err := f.repos.Groups.GroupCreate(owner.Context, "Separate fixture group", member.ID)
			require.NoError(t, err)
			// The same account remains a member of another collection, but not
			// entitled to manage a notifier belonging to its former collection.
			owned, err := f.repos.Notifiers.Create(owner.Context, owner.GID, owner.UID, repo.NotifierCreate{Name: "Owner", URL: "fixture-owner", IsActive: true})
			require.NoError(t, err)
			former, err := f.repos.Notifiers.Create(owner.Context, owner.GID, member.ID, repo.NotifierCreate{Name: "Member", URL: "fixture-member", IsActive: true})
			require.NoError(t, err)
			otherDestination, err := f.repos.Notifiers.Create(owner.Context, other.ID, member.ID, repo.NotifierCreate{Name: "Other", URL: "fixture-other", IsActive: true})
			require.NoError(t, err)
			_, err = f.repos.Notifiers.Update(owner.Context, member.ID, former.ID, repo.NotifierUpdate{Name: "Member updated", IsActive: true})
			require.NoError(t, err)
			collection, err := f.repos.Groups.GroupByID(owner.Context, owner.GID)
			require.NoError(t, err)
			_, err = f.repos.Groups.GroupUpdate(owner.Context, owner.GID, repo.GroupUpdate{Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)}})
			require.NoError(t, err)
			store := f.repos.Garage.ReminderStore(false)
			memberScope := reminders.Scope{GroupID: owner.GID, ItemID: item.ID, DestinationID: former.ID}
			allowed, err := store.CanSend(owner.Context, memberScope)
			require.NoError(t, err)
			require.True(t, allowed)
			_, err = f.repos.Groups.RemoveMember(owner.Context, owner.GID, member.ID, owner.UID)
			require.NoError(t, err)

			active, err := f.repos.Notifiers.GetActiveByGroup(owner.Context, owner.GID)
			require.NoError(t, err)
			if assert.Len(t, active, 1) { // compare exact destination on success
				require.Equal(t, owned.ID, active[0].ID)
			}
			active, err = f.repos.Notifiers.GetActiveByGroup(owner.Context, other.ID)
			require.NoError(t, err)
			require.Len(t, active, 1)
			require.Equal(t, otherDestination.ID, active[0].ID)
			listed, err := f.repos.Notifiers.GetByUser(owner.Context, member.ID, owner.GID)
			require.NoError(t, err)
			assert.Empty(t, listed)
			_, err = f.repos.Notifiers.Update(owner.Context, member.ID, former.ID, repo.NotifierUpdate{Name: "Redirected", URL: new("fixture-redirected"), IsActive: true})
			assert.True(t, ent.IsNotFound(err), "former member update must be rejected: %v", err)
			_, err = f.repos.Notifiers.Create(owner.Context, owner.GID, member.ID, repo.NotifierCreate{Name: "Unauthorized", URL: "fixture-unauthorized", IsActive: true})
			assert.True(t, ent.IsNotFound(err), "stale create must be rejected: %v", err)
			allowed, err = store.CanSend(owner.Context, memberScope)
			require.NoError(t, err)
			assert.False(t, allowed, "claimed dispatch must not be sent after membership removal")
			// The old row (and any associated delivery evidence) is retained,
			// but the former member cannot mutate or delete it.
			err = f.repos.Notifiers.Delete(owner.Context, member.ID, former.ID)
			assert.True(t, ent.IsNotFound(err), "former member deletion must be rejected: %v", err)
			stored, err := f.client.Notifier.Get(owner.Context, former.ID)
			require.NoError(t, err)
			assert.Equal(t, "Member updated", stored.Name)
			assert.Equal(t, "fixture-member", stored.URL)
			_, err = f.repos.Notifiers.Update(owner.Context, member.ID, otherDestination.ID, repo.NotifierUpdate{Name: "Other updated", IsActive: true})
			require.NoError(t, err)
			require.NoError(t, f.repos.Notifiers.Delete(owner.Context, member.ID, otherDestination.ID))
			memberScope.DestinationID = owned.ID
			allowed, err = store.CanSend(owner.Context, memberScope)
			require.NoError(t, err)
			require.True(t, allowed)
		})
	}
}

func TestLegacyNotifierRevocationDelivery(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, revokeDuringSweep := range []bool{false, true} {
				name := "before sweep"
				if revokeDuringSweep {
					name = "during first delivery"
				}
				t.Run(name, func(t *testing.T) {
					owner, item := usageFixture(t, f)
					member := notifierMember(t, f, owner)
					revoke := func() error {
						_, err := f.repos.Groups.RemoveMember(owner.Context, owner.GID, member.ID, owner.UID)
						return err
					}
					var firstCalls, revokedCalls atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						_, err := io.Copy(io.Discard, r.Body)
						if err != nil {
							t.Error(err)
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						switch r.URL.Path {
						case "/owner":
							firstCalls.Add(1)
							if revokeDuringSweep {
								if err := revoke(); err != nil {
									t.Error(err)
									w.WriteHeader(http.StatusInternalServerError)
									return
								}
							}
						case "/former":
							revokedCalls.Add(1)
						default:
							t.Error("unexpected fixture recipient", r.URL.Path)
						}
						w.WriteHeader(http.StatusNoContent)
					}))
					defer server.Close()
					url := "generic+http://" + strings.TrimPrefix(server.URL, "http://")
					_, err := f.repos.Notifiers.Create(owner.Context, owner.GID, owner.UID, repo.NotifierCreate{Name: "A owner", URL: url + "/owner", IsActive: true})
					require.NoError(t, err)
					_, err = f.repos.Notifiers.Create(owner.Context, owner.GID, member.ID, repo.NotifierCreate{Name: "B member", URL: url + "/former", IsActive: true})
					require.NoError(t, err)
					group, err := f.repos.Groups.GroupByID(owner.Context, owner.GID)
					require.NoError(t, err)
					today, _, err := legacyReminderDays(group.Garage, usageTestNow)
					require.NoError(t, err)
					_, err = f.repos.MaintEntry.Create(owner.Context, owner.GID, item.ID, repo.MaintenanceEntryCreate{Name: "Synthetic maintenance", ScheduledDate: today})
					require.NoError(t, err)
					if !revokeDuringSweep {
						require.NoError(t, revoke())
					}
					worker := BackgroundService{repos: f.repos, notifierConfig: &config.NotifierConf{AllowNets: []string{"127.0.0.1/32"}}}
					require.NoError(t, worker.sendLegacyNotifiers(owner.Context, group, usageTestNow))
					require.EqualValues(t, 1, firstCalls.Load(), "authorized owner must receive the reminder")
					assert.Zero(t, revokedCalls.Load(), "former member must receive no collection data")
				})
			}
		})
	}
}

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
