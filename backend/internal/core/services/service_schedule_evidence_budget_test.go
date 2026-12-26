package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleconditionreport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const budgetConditionSignal = "brake_condition"

func overBudgetConditionArchive(t *testing.T, data []byte) []byte {
	t.Helper()
	const extraReports = 500
	return rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
		switch name {
		case "manifest.json":
			var manifest Manifest
			require.NoError(t, json.Unmarshal(payload, &manifest))
			manifest.Counts["schedule_condition_reports"] += extraReports
			updated, err := json.Marshal(manifest)
			require.NoError(t, err)
			return updated
		case "schedule_condition_reports.json":
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(payload, &rows))
			require.Len(t, rows, 1)
			for range extraReports {
				row := map[string]any{"id": uuid.NewString()}
				for _, key := range []string{"entity_id", "signal", "date", "created_at", "updated_at"} {
					row[key] = rows[0][key]
				}
				rows = append(rows, row)
			}
			updated, err := json.Marshal(rows)
			require.NoError(t, err)
			return updated
		default:
			return payload
		}
	})
}

func TestServiceScheduleEvidenceBudget(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("condition reports", func(t *testing.T) { verifyScheduleConditionBudget(t, f) })
			t.Run("decision history", func(t *testing.T) { verifyScheduleDecisionBudget(t, f) })
			t.Run("matching service history", func(t *testing.T) { verifyScheduleLineEvidenceBudget(t, f) })
		})
	}
}

func seedBudgetConditionRule(t *testing.T, g *GarageService, sc Context, item uuid.UUID) {
	t.Helper()
	plan, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Budget test plan", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "budget-condition-plan-" + item.String(),
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Condition inspection", Mode: "condition", OperationRevision: 1, Confirmed: true,
			Target:          garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
			ConditionSignal: budgetConditionSignal, ConditionCompare: garage.ServiceConditionIndicator,
		},
		RequestKey: "budget-condition-rule-" + item.String(),
	}, usageTestNow)
	require.NoError(t, err)
}

func verifyScheduleConditionBudget(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	seedBudgetConditionRule(t, g, sc, item.ID)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Independent schedule", Quantity: 1})
	require.NoError(t, err)
	seedBudgetConditionRule(t, g, sc, other.ID)

	reports := make([]*ent.ScheduleConditionReportCreate, 0, 499)
	for range 499 {
		reports = append(reports, f.client.ScheduleConditionReport.Create().SetEntityID(item.ID).SetSignal("unrelated signal").
			SetDate(scheduleEventDay))
	}
	require.NoError(t, f.client.ScheduleConditionReport.CreateBulk(reports...).Exec(sc))
	settings := repo.ScheduleConditionSettings{Signal: budgetConditionSignal, Date: scheduleEventDay, Verified: true, IndicatedDue: true}
	selected, err := g.SaveScheduleCondition(sc, item.ID, uuid.Nil, repo.ScheduleConditionUpdate{
		ScheduleConditionSettings: settings, RequestKey: "last-within-budget",
	}, usageTestNow)
	require.NoError(t, err)
	exact, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, exact.ProjectionLimited)
	require.Len(t, exact.Conditions, 500)
	require.Len(t, exact.Statuses, 1)
	require.Equal(t, garage.ScheduleDue, exact.Statuses[0].State)
	require.Equal(t, selected.ID, exact.Statuses[0].Occurrence.ContextID)

	settings.Date = "2026-12-23"
	_, err = g.SaveScheduleCondition(sc, item.ID, uuid.Nil, repo.ScheduleConditionUpdate{
		ScheduleConditionSettings: settings, RequestKey: "one-over-budget",
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	count, err := f.client.ScheduleConditionReport.Query().Where(scheduleconditionreport.EntityID(item.ID)).Count(sc)
	require.NoError(t, err)
	require.Equal(t, 500, count)
	legacy, err := f.client.ScheduleConditionReport.Create().SetEntityID(item.ID).SetSignal(budgetConditionSignal).SetDate(settings.Date).Save(sc)
	require.NoError(t, err)
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Empty(t, limited.Statuses)
	require.Empty(t, limited.Upcoming)
	require.Len(t, limited.Conditions, 50)
	require.Equal(t, legacy.ID, limited.Conditions[0].ID)
	require.True(t, limited.CanWrite)
	page, err := g.ServiceUpcoming(sc, uuid.Nil, 5, usageTestNow)
	require.NoError(t, err)
	items := make(map[uuid.UUID]repo.ServiceUpcomingItem)
	for _, entry := range page.Items {
		items[entry.ItemID] = entry
	}
	require.Len(t, items, 2)
	require.True(t, items[item.ID].ProjectionLimited)
	require.False(t, items[other.ID].ProjectionLimited)
	require.Len(t, items[other.ID].Upcoming, 1)

	_, err = g.DeleteScheduleCondition(sc, item.ID, legacy.ID, repo.ScheduleDelete{
		RequestKey: "remove-legacy-report", ExpectedRevision: limited.Conditions[0].Revision,
	}, usageTestNow)
	require.NoError(t, err)
	recovered, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, exact, recovered)
}

func verifyScheduleDecisionBudget(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	seedBudgetConditionRule(t, g, sc, item.ID)
	out, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, out.Statuses, 1)
	key := out.Statuses[0].Occurrence
	const budget = 4096
	for remaining := budget; remaining > 0; remaining -= 200 {
		batch := make([]*ent.ScheduleDecisionCreate, 0, min(remaining, 200))
		for range cap(batch) {
			batch = append(batch, f.client.ScheduleDecision.Create().SetScheduleRevisionID(key.RevisionID).
				SetSlot(key.Slot).SetPhase(key.Phase).SetKind(string(garage.ServiceClear)))
		}
		require.NoError(t, f.client.ScheduleDecision.CreateBulk(batch...).Exec(sc))
	}
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceSkip, Reason: "Wait for inspection"},
		RequestKey:                "decision-over-budget",
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	count, err := f.client.ScheduleDecision.Query().Count(sc)
	require.NoError(t, err)
	require.Equal(t, budget, count)
	after, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, out, after)
}

func verifyScheduleLineEvidenceBudget(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	seedBudgetConditionRule(t, g, sc, item.ID)
	visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "evidence-visit"}, Title: "Service evidence", Date: scheduleEventDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
	line, err := f.client.ServiceLine.Get(sc, visit.Lines[0].ID)
	require.NoError(t, err)
	const extraLines = 4096
	for offset := 0; offset < extraLines; offset += 200 {
		batch := make([]*ent.ServiceLineCreate, 0, min(extraLines-offset, 200))
		for n := range cap(batch) {
			batch = append(batch, f.client.ServiceLine.Create().SetVisitID(visit.ID).SetLineOrder(line.LineOrder+1+offset+n).
				SetOperationKey(line.OperationKey).SetOperationRevision(line.OperationRevision).SetAction(line.Action).
				SetEffect("other_effect").SetCategory(line.Category).SetDefinition(line.Definition).SetAnswers(line.Answers))
		}
		require.NoError(t, f.client.ServiceLine.CreateBulk(batch...).Exec(sc))
	}
	exact, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, exact.ProjectionLimited)
	require.Len(t, exact.Statuses, 1)
	require.NoError(t, f.client.ServiceLine.Update().Where(serviceline.VisitID(visit.ID)).SetEffect(line.Effect).Exec(sc))
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Empty(t, limited.Statuses)
	count, err := f.client.ServiceLine.Query().Where(serviceline.VisitID(visit.ID)).Count(sc)
	require.NoError(t, err)
	require.Equal(t, extraLines+1, count)
}
