package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type scheduleZoneCase struct {
	name, kind, zone, collectionDay, localDay, nextLocalDay string
	now                                                     time.Time
	phase                                                   garage.ServiceTaskPhase
	session                                                 int
}

func TestServiceScheduleContextLocalDay(t *testing.T) {
	ahead := time.Date(2026, 12, 26, 23, 0, 0, 0, time.UTC)
	behind := time.Date(2026, 12, 27, 6, 30, 0, 0, time.UTC)
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, test := range []scheduleZoneCase{
				{name: "ride ahead of collection", kind: "ride", zone: "Asia/Tokyo", now: ahead,
					collectionDay: "2026-12-26", localDay: "2026-12-27", nextLocalDay: "2026-12-28", phase: garage.ServicePreRide},
				{name: "ride behind collection", kind: "ride", zone: "America/Los_Angeles", now: behind,
					collectionDay: "2026-12-27", localDay: "2026-12-26", nextLocalDay: "2026-12-27", phase: garage.ServicePreRide},
				{name: "track session ahead of collection", kind: scheduleTestTrack, zone: "Asia/Tokyo", now: ahead,
					collectionDay: "2026-12-26", localDay: "2026-12-27", nextLocalDay: "2026-12-28", phase: garage.ServiceEventPreSession, session: 1},
			} {
				t.Run(test.name, func(t *testing.T) { verifyScheduleContextLocalDay(t, f, test) })
			}
		})
	}
}

func verifyScheduleContextLocalDay(t *testing.T, f garageFixture, test scheduleZoneCase) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Inspection plan", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "zone-plan",
	}, test.now)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Inspection", OperationRevision: 1, Mode: string(test.phase),
			Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect}, Confirmed: true},
		RequestKey: "zone-rule",
	}, test.now)
	require.NoError(t, err)
	settings := repo.ScheduleContextSettings{
		Kind: test.kind, Name: "Outing", Date: test.nextLocalDay, TimeZone: test.zone, SessionCount: 1, SessionsOpened: 1,
	}
	_, err = g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
		ScheduleContextSettings: settings, RequestKey: "future-outing",
	}, test.now)
	require.ErrorIs(t, err, garage.ErrServiceInterval)
	settings.Date = test.localDay
	event, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
		ScheduleContextSettings: settings, RequestKey: "opened-outing",
	}, test.now)
	require.NoError(t, err)
	snapshot := func(now time.Time) repo.ServiceScheduleSnapshot {
		t.Helper()
		out, err := g.ServiceSchedules(sc, item.ID, now)
		require.NoError(t, err)
		require.Len(t, out.Statuses, 1)
		return out
	}
	out := snapshot(test.now)
	require.Equal(t, test.collectionDay, out.Today)
	require.Equal(t, scheduleTestZone, out.TimeZone)
	status := out.Statuses[0]
	require.NotNil(t, status.CompletionToday)
	require.Equal(t, test.localDay, *status.CompletionToday)
	require.Equal(t, event.ID, status.Occurrence.ContextID)
	require.Equal(t, string(test.phase), status.Occurrence.Phase)
	require.Equal(t, test.session, status.Occurrence.Session)
	require.Equal(t, garage.ScheduleDue, status.State)
	require.Len(t, out.Upcoming, 1)
	require.True(t, out.Upcoming[0].Actionable)

	decision := repo.ScheduleDecisionUpdate{
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{
			Occurrence: status.Occurrence, Kind: garage.ServiceSnooze, UntilDate: test.localDay,
		},
		RequestKey: "snooze-outing",
	}
	_, err = g.ApplyScheduleDecision(sc, item.ID, decision, test.now)
	require.ErrorIs(t, err, garage.ErrServiceInterval)
	decision.UntilDate = test.nextLocalDay
	_, err = g.ApplyScheduleDecision(sc, item.ID, decision, test.now)
	require.NoError(t, err)
	require.NotNil(t, snapshot(test.now).Statuses[0].Decision)
	require.Nil(t, snapshot(test.now.Add(24 * time.Hour)).Statuses[0].Decision)

	storage, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
		ScheduleContextSettings: repo.ScheduleContextSettings{
			Kind: "storage", Name: "Storage", Date: test.collectionDay, TimeZone: scheduleTestZone,
		},
		RequestKey: "zone-storage",
	}, test.now)
	require.NoError(t, err)
	out = snapshot(test.now)
	require.Equal(t, "in_storage", out.Statuses[0].Suppression)
	require.Empty(t, out.Upcoming)
	_, err = g.DeleteScheduleContext(sc, item.ID, storage.ID, repo.ScheduleDelete{
		ExpectedRevision: 1, RequestKey: "remove-zone-storage",
	}, test.now)
	require.NoError(t, err)

	// A date-only visit may already exist when viewing the checklist in a different zone.
	// Save it at a time when both zones accept that date.
	visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "local-visit"}, Title: "Outing inspection", Date: test.localDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
	}, false, test.now.Add(24*time.Hour))
	require.NoError(t, err)
	link, err := g.LinkScheduleCompletion(sc, item.ID, repo.ScheduleCompletionUpdate{
		Occurrence: status.Occurrence, ServiceLineID: visit.Lines[0].ID, RequestKey: "local-completion",
	}, test.now)
	require.NoError(t, err)
	completed := snapshot(test.now).Statuses[0]
	require.Equal(t, garage.ScheduleCompleted, completed.State)
	require.Equal(t, link.ID, completed.ChecklistLinkID)
	require.Equal(t, visit.Lines[0].ID, completed.CompletionID)
	require.Equal(t, &garage.ServiceDateRange{Earliest: test.localDay, Latest: test.localDay}, completed.Window)
}
