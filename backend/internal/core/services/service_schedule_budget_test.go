package services

import (
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestServiceScheduleProjectionBudget(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			t.Run("aggregate status limit", func(t *testing.T) {
				verifyScheduleStatusBudget(t, f, sc, item)
			})
			t.Run("contexts without rules", func(t *testing.T) {
				verifyScheduleContextBudget(t, f)
			})
		})
	}
}

func verifyScheduleStatusBudget(t *testing.T, f garageFixture, sc Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	track := func(key string, sessions int) repo.ScheduleContextUpdate {
		return repo.ScheduleContextUpdate{RequestKey: key, ScheduleContextSettings: repo.ScheduleContextSettings{
			Kind: scheduleTestTrack, Name: key, Date: scheduleEventDay, TimeZone: scheduleTestZone, SessionCount: sessions,
		}}
	}
	rule := func(key string) repo.ScheduleRuleUpdate {
		return repo.ScheduleRuleUpdate{RequestKey: key, ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: key, Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
			OperationRevision: 1, Mode: string(garage.ServiceEventPreSession), Confirmed: true,
		}}
	}
	plans := make([]uuid.UUID, 0, 2)
	var editedRuleID uuid.UUID
	for _, name := range []string{"Track prep", "Track inspections"} {
		plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
			SchedulePlanSettings: repo.SchedulePlanSettings{Name: name, Basis: garage.ServicePlanTrack, Enabled: true}, RequestKey: name,
		}, usageTestNow)
		require.NoError(t, err)
		plans = append(plans, plan.ID)
		for n := range 10 {
			saved, err := g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, rule(fmt.Sprintf("%s rule %d", name, n)), usageTestNow)
			require.NoError(t, err)
			editedRuleID = saved.ID
		}
	}
	for _, sessions := range []int{60, 40} {
		in := track(fmt.Sprintf("track with %d sessions", sessions), sessions)
		in.SessionsOpened = 1
		_, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.NoError(t, err)
	}
	exact, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, exact.ProjectionLimited)
	require.Len(t, exact.Statuses, 2000)
	require.Len(t, exact.Upcoming, 2)

	_, err = g.SaveScheduleContext(sc, item.ID, uuid.Nil, track("one too many", 1), usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	_, err = g.SaveScheduleRule(sc, item.ID, plans[0], uuid.Nil, rule("extra rule"), usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	source, err := f.client.SchedulePlan.Get(sc, plans[0])
	require.NoError(t, err)
	_, err = g.CloneSchedulePlan(sc, item.ID, plans[0], repo.SchedulePlanClone{
		Name: "Over budget clone", ExpectedRevision: source.Revision, RequestKey: "over budget clone",
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)

	empty := track("empty track", 0)
	added, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, empty, usageTestNow)
	require.NoError(t, err)
	extra := track("empty track", 1)
	extra.RequestKey, extra.ExpectedRevision = "add session", 1
	_, err = g.SaveScheduleContext(sc, item.ID, added.ID, extra, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	row, err := f.client.ScheduleContext.Get(sc, added.ID)
	require.NoError(t, err)
	require.Equal(t, 0, row.SessionCount)
	require.Equal(t, 1, row.Revision)
	after, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, after.Plans, 2)
	require.Len(t, after.Contexts, 3)
	require.Equal(t, exact.Statuses, after.Statuses)

	reduced := rule("change rule to pre-ride")
	reduced.Mode, reduced.ExpectedRevision = string(garage.ServicePreRide), 1
	_, err = g.SaveScheduleRule(sc, item.ID, plans[1], editedRuleID, reduced, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleContext(sc, item.ID, added.ID, extra, usageTestNow)
	require.NoError(t, err)
	increased := rule("change rule back to pre-session")
	increased.ExpectedRevision = 2
	_, err = g.SaveScheduleRule(sc, item.ID, plans[1], editedRuleID, increased, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	_, err = g.PreviewScheduleRule(sc, item.ID, plans[1], editedRuleID, increased, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	revisions, err := g.ScheduleRuleRevisions(sc, item.ID, plans[1], editedRuleID, 0, 10)
	require.NoError(t, err)
	require.Len(t, revisions.Rules, 2)
	empty.RequestKey, empty.ExpectedRevision = "remove the extra session", 2
	_, err = g.SaveScheduleContext(sc, item.ID, added.ID, empty, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plans[1], editedRuleID, increased, usageTestNow)
	require.NoError(t, err)

	// Simulate data written before the budget was enforced.
	require.NoError(t, f.client.ScheduleContext.UpdateOneID(added.ID).SetSessionCount(1).Exec(sc))
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.True(t, limited.CanWrite)
	require.Empty(t, limited.Statuses)
	require.Empty(t, limited.Upcoming)
	require.Len(t, limited.Contexts, 3)
	require.Len(t, limited.Plans, 2)
	require.Empty(t, limited.Plans[0].Rules)
	verifyLimitedSchedulePage(t, f, sc, item.ID)

	empty.RequestKey, empty.ExpectedRevision = "recover by reducing sessions", 3
	_, err = g.SaveScheduleContext(sc, item.ID, added.ID, empty, usageTestNow)
	require.NoError(t, err)
	recovered, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, recovered.ProjectionLimited)
	require.Len(t, recovered.Statuses, 2000)

	require.NoError(t, f.client.ScheduleContext.UpdateOneID(added.ID).SetSessionCount(1).Exec(sc))
	_, err = g.DeleteScheduleContext(sc, item.ID, added.ID, repo.ScheduleDelete{
		ExpectedRevision: 4, RequestKey: "delete oversized event",
	}, usageTestNow)
	require.NoError(t, err)
	recovered, err = g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, recovered.ProjectionLimited)
	require.Len(t, recovered.Statuses, 2000)
}

func verifyLimitedSchedulePage(t *testing.T, f garageFixture, sc Context, limitedID uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	for n := range 5 {
		name := fmt.Sprintf("Other active item %d", n)
		item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: 1})
		require.NoError(t, err)
		_, err = g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
			SchedulePlanSettings: repo.SchedulePlanSettings{Name: name, Basis: garage.ServicePlanTrack, Enabled: true}, RequestKey: name,
		}, usageTestNow)
		require.NoError(t, err)
	}
	page, err := g.ServiceUpcoming(sc, uuid.Nil, 100, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, page.NextCursor)
	next, err := g.ServiceUpcoming(sc, *page.NextCursor, 100, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, next.NextCursor)
	page.Items = append(page.Items, next.Items...)
	require.Len(t, page.Items, 1)
	require.Equal(t, limitedID, page.Items[0].ItemID)
	require.True(t, page.Items[0].ProjectionLimited)
	require.Empty(t, page.Items[0].Upcoming)
}

func verifyScheduleContextBudget(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	ride := func(name string) *ent.ScheduleContextCreate {
		return f.client.ScheduleContext.Create().SetEntityID(item.ID).SetKind("ride").
			SetName(name).SetDate(scheduleEventDay).SetTimeZone(scheduleTestZone)
	}
	events := make([]*ent.ScheduleContextCreate, 0, 250)
	for n := range 250 {
		events = append(events, ride(fmt.Sprintf("Ride %03d", n)))
	}
	require.NoError(t, f.client.ScheduleContext.CreateBulk(events...).Exec(sc))
	g := f.svc.Garage
	exact, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, exact.Contexts, 250)
	require.False(t, exact.ProjectionLimited)
	_, err = g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{
		RequestKey: "ride beyond limit", ScheduleContextSettings: repo.ScheduleContextSettings{
			Kind: "ride", Name: "Next ride", Date: scheduleEventDay, TimeZone: scheduleTestZone,
		},
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	count, err := f.client.ScheduleContext.Query().Where(schedulecontext.EntityID(item.ID)).Count(sc)
	require.NoError(t, err)
	require.Equal(t, 250, count)
	require.NoError(t, ride("Legacy extra ride").Exec(sc))
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Len(t, limited.Contexts, 250)
	require.Empty(t, limited.Statuses)
}
