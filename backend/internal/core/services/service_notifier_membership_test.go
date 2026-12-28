package services

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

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
