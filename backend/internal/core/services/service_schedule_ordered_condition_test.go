package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestScheduleOrderedSameVisitConditionDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Ordered reports plan", Basis: garage.ServicePlanPreventive, Enabled: true}, RequestKey: "ordered-plan"}, usageTestNow)
			require.NoError(t, err)
			const signal = "ordered_inspection_measurement"
			_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Ordered condition", Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect}, OperationRevision: 1, Mode: wheelConditionTestMode, ConditionSignal: signal, ConditionCompare: garage.ServiceConditionIndicator, Confirmed: true}, RequestKey: "ordered-rule"}, usageTestNow)
			require.NoError(t, err)
			const day = "2026-12-24"
			visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "ordered-condition-visit"}, Title: "Sequential observations", Date: day, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)}}, false, usageTestNow)
			require.NoError(t, err)
			save := func(id uuid.UUID, revision, order int, due bool, key string) repo.ScheduleConditionView {
				t.Helper()
				report, err := g.SaveScheduleCondition(sc, item.ID, id, repo.ScheduleConditionUpdate{RequestKey: key, ExpectedRevision: revision, ScheduleConditionSettings: repo.ScheduleConditionSettings{VisitID: &visit.ID, Date: day, Signal: signal, Order: order, IndicatedDue: due, Verified: true, AfterService: true}}, usageTestNow)
				require.NoError(t, err)
				snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
				require.NoError(t, err)
				for _, row := range snapshot.Conditions {
					if row.ID == report.ID {
						return row
					}
				}
				t.Fatalf("saved condition %s missing from snapshot", report.ID)
				return repo.ScheduleConditionView{}
			}
			// Persist in reverse order. Explicit day order, not storage/UUID order,
			// chooses the second observation and supersedes the earlier due indicator.
			later := save(uuid.Nil, 0, 2, false, "ordered-later")
			first := save(uuid.Nil, 0, 1, true, "ordered-first")
			read := func() garage.ServicePlanProgress {
				t.Helper()
				snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
				require.NoError(t, err)
				require.Len(t, snapshot.Statuses, 1)
				return snapshot.Statuses[0]
			}
			current := read()
			require.Equal(t, garage.ScheduleUpcoming, current.State)
			require.NotNil(t, current.Condition)
			require.Equal(t, later.ID, current.Condition.ID)
			require.Equal(t, later.ID, current.Occurrence.ContextID)
			first = save(first.ID, first.Revision, 2, true, "ordered-equal")
			current = read()
			require.Equal(t, garage.ScheduleReview, current.State)
			require.Equal(t, []string{"uncertain_measurement_chronology"}, current.Reasons)
			require.Nil(t, current.Condition)
			first = save(first.ID, first.Revision, 0, true, "ordered-missing")
			current = read()
			require.Equal(t, garage.ScheduleReview, current.State)
			require.Equal(t, []string{"uncertain_measurement_chronology"}, current.Reasons)
			first = save(first.ID, first.Revision, 3, true, "ordered-corrected")
			current = read()
			require.Equal(t, garage.ScheduleDue, current.State)
			require.NotNil(t, current.Condition)
			require.Equal(t, first.ID, current.Condition.ID)
		})
	}
}
