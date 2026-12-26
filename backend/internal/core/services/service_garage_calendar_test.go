package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageReminderEventCalendar(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("west of UTC across DST", func(t *testing.T) {
				clock := time.Date(2026, 3, 8, 7, 55, 0, 0, time.UTC)
				sc, collection, events := seedGarageEventCalendar(t, f, clock, "America/Los_Angeles", "2026-03-08", "2026-03-09")
				fake := newEventReminderClock(t, f, sc, collection, clock)
				fake.sweep(clock, true)
				fake.expectNext("2026-03-08T08:00:00Z")
				fake.sweep(clock.Add(4*time.Minute), false)
				fake.expectLast(clock)
				require.Empty(t, fake.sent)
				fake.sweep(clock.Add(5*time.Minute), false)
				require.Equal(t, events[:1], fake.sent)
				fake.expectNext("2026-03-09T00:00:00Z")

				utcMidnight := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
				fake.sweep(utcMidnight, false)
				fake.expectNext("2026-03-09T07:00:00Z")
				fake.sweep(utcMidnight.Add(7*time.Hour-time.Minute), false)
				require.Equal(t, events[:1], fake.sent)
				fake.expectLast(utcMidnight)
				fake.sweep(utcMidnight.Add(7*time.Hour+17*time.Minute), false)
				require.Equal(t, events, fake.sent)
				fake.sweep(utcMidnight.Add(9*time.Hour), false)
				require.Equal(t, events, fake.sent)
			})
			t.Run("east of UTC after a missed sweep", func(t *testing.T) {
				clock := time.Date(2026, 12, 22, 14, 55, 0, 0, time.UTC)
				sc, collection, events := seedGarageEventCalendar(t, f, clock, "Asia/Tokyo", "2026-12-23")
				fake := newEventReminderClock(t, f, sc, collection, clock)
				fake.sweep(clock, true)
				fake.expectNext("2026-12-22T15:00:00Z")
				fake.sweep(clock.Add(time.Minute), false)
				require.Empty(t, fake.sent)
				fake.sweep(clock.Add(15*time.Minute), false)
				require.Equal(t, events, fake.sent)
				fake.sweep(clock.Add(16*time.Minute), false)
				require.Equal(t, events, fake.sent)
			})
			t.Run("ride snooze ends at ride midnight", func(t *testing.T) {
				verifyRideReminderCalendar(t, f)
			})
		})
	}
}

func verifyRideReminderCalendar(t *testing.T, f garageFixture) {
	t.Helper()
	now := time.Date(2026, 12, 26, 14, 55, 0, 0, time.UTC)
	sc, item := usageFixture(t, f)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	collection, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency,
		Garage: &repo.GarageSettingsUpdate{TimeZone: new("UTC"), RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	_, err = f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Pre-ride fixture", URL: "ride-calendar-stub", IsActive: true,
	})
	require.NoError(t, err)
	g := f.svc.Garage
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Ride check", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "ride-calendar-plan",
	}, now)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "ride-calendar-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Inspect before riding",
			Target: garage.ServiceTarget{Operation: appointmentInspect, Effect: appointmentInspection},
			Mode:   string(garage.ServicePreRide), OperationRevision: 1, Confirmed: true},
	}, now)
	require.NoError(t, err)
	ride, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
		RequestKey: "ride-calendar-event",
		ScheduleContextSettings: repo.ScheduleContextSettings{
			Kind: "ride", Name: "Tokyo ride", Date: now.Format(time.DateOnly), TimeZone: "Asia/Tokyo", SessionCount: 1, SessionsOpened: 1,
		},
	}, now)
	require.NoError(t, err)
	state, err := g.ServiceSchedules(sc, item.ID, now)
	require.NoError(t, err)
	require.Len(t, state.Statuses, 1)
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
		RequestKey: "ride-calendar-snooze",
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{
			Occurrence: state.Statuses[0].Occurrence, Kind: garage.ServiceSnooze, UntilDate: now.AddDate(0, 0, 1).Format(time.DateOnly),
		},
	}, now)
	require.NoError(t, err)

	fake := newEventReminderClock(t, f, sc, collection, now)
	fake.sweep(now, true)
	fake.expectNext("2026-12-26T15:00:00Z")
	fake.sweep(now.Add(4*time.Minute), false)
	require.Empty(t, fake.sent)
	fake.sweep(now.Add(5*time.Minute), false)
	require.Equal(t, []uuid.UUID{ride.ID}, fake.sent)
	fake.sweep(now.Add(time.Hour), true)
	require.Equal(t, []uuid.UUID{ride.ID}, fake.sent)
}

type eventReminderClock struct {
	t          *testing.T
	worker     *BackgroundService
	scope      Context
	collection repo.Group
	engine     reminders.Engine
	now        time.Time
	sent       []uuid.UUID
}

func newEventReminderClock(t *testing.T, f garageFixture, sc Context, collection repo.Group, now time.Time) *eventReminderClock {
	t.Helper()
	clock := &eventReminderClock{t: t, worker: f.svc.BackgroundService, scope: sc, collection: collection, now: now}
	clock.engine = reminders.Engine{
		Store: f.repos.Garage.ReminderStore(false), Now: func() time.Time { return clock.now },
		Send: func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
			require.Len(t, dispatch.Sources, 1)
			require.Equal(t, reminders.Due, dispatch.Sources[0].Stage)
			clock.sent = append(clock.sent, dispatch.Sources[0].Occurrence.ContextID)
			return reminders.Accepted
		},
	}
	return clock
}

func (c *eventReminderClock) sweep(now time.Time, startup bool) {
	c.t.Helper()
	c.now = now
	require.NoError(c.t, c.worker.sweepGarageCollection(c.scope, c.worker.repos.Garage.ReminderStore(false), c.engine, c.collection, startup))
}

func (c *eventReminderClock) expectNext(wanted string) {
	c.t.Helper()
	run, err := c.worker.repos.Garage.ReminderStore(false).RunState(c.scope, c.scope.GID)
	require.NoError(c.t, err)
	require.NotNil(c.t, run.NextCalendarAt)
	require.Equal(c.t, wanted, run.NextCalendarAt.UTC().Format(time.RFC3339))
}

func (c *eventReminderClock) expectLast(wanted time.Time) {
	c.t.Helper()
	run, err := c.worker.repos.Garage.ReminderStore(false).RunState(c.scope, c.scope.GID)
	require.NoError(c.t, err)
	require.NotNil(c.t, run.LastEvaluatedAt)
	require.True(c.t, wanted.Equal(*run.LastEvaluatedAt))
}

func seedGarageEventCalendar(t *testing.T, f garageFixture, now time.Time, zone string, dates ...string) (Context, repo.Group, []uuid.UUID) {
	t.Helper()
	sc, item := usageFixture(t, f)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	collection, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency,
		Garage: &repo.GarageSettingsUpdate{TimeZone: new("UTC"), RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	_, err = f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Track day fixture", URL: "event-calendar-stub", IsActive: true,
	})
	require.NoError(t, err)
	g := f.svc.Garage
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Track preparation", Basis: garage.ServicePlanTrack, Enabled: true},
		RequestKey:           "event-calendar-plan",
	}, now)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "event-calendar-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Inspect on event day",
			Target: garage.ServiceTarget{Operation: appointmentInspect, Effect: appointmentInspection},
			Mode:   string(garage.ServiceEventPreparation), OperationRevision: 1, Confirmed: true},
	}, now)
	require.NoError(t, err)
	var ids []uuid.UUID
	for _, date := range dates {
		occasion, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
			RequestKey: "event-calendar-" + date,
			ScheduleContextSettings: repo.ScheduleContextSettings{
				Kind: "track", Name: "Track date " + date, Date: date, TimeZone: zone, SessionCount: 1,
			},
		}, now)
		require.NoError(t, err)
		ids = append(ids, occasion.ID)
	}
	return sc, collection, ids
}
