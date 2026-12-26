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

func TestScheduleConditionReviewDecisionsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
				SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Condition plan", Basis: garage.ServicePlanPreventive, Enabled: true},
				RequestKey:           "condition-review-plan",
			}, usageTestNow)
			require.NoError(t, err)
			const signal = "condition_review_indicator"
			_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
				ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
					Name: "Condition check", Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
					OperationRevision: 1, Mode: "condition", ConditionSignal: signal, ConditionCompare: garage.ServiceConditionIndicator, Confirmed: true,
				},
				RequestKey: "condition-review-rule",
			}, usageTestNow)
			require.NoError(t, err)
			read := func(now time.Time) garage.ServicePlanProgress {
				t.Helper()
				snapshot, err := g.ServiceSchedules(sc, item.ID, now)
				require.NoError(t, err)
				require.Len(t, snapshot.Statuses, 1)
				return snapshot.Statuses[0]
			}
			upcoming := func(now time.Time) []repo.ServiceUpcomingItem {
				t.Helper()
				page, err := g.ServiceUpcoming(sc, uuid.Nil, 10, now)
				require.NoError(t, err)
				return page.Items
			}
			original := read(usageTestNow)
			require.Equal(t, garage.ScheduleReview, original.State)
			require.Equal(t, []string{"unmeasured_condition"}, original.Reasons)
			require.Len(t, upcoming(usageTestNow), 1)

			apply := func(key string, occurrence garage.ServiceOccurrenceKey, kind garage.ServiceDecisionKind, reason, until string) garage.ServiceOccurrenceDecision {
				t.Helper()
				decision := garage.ServiceOccurrenceDecision{Occurrence: occurrence, Kind: kind, Reason: reason, UntilDate: until}
				_, err := g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
					RequestKey: key, ServiceOccurrenceDecision: decision,
				}, usageTestNow)
				require.NoError(t, err)
				return decision
			}

			skip := apply("skip-review", original.Occurrence, garage.ServiceSkip, "Waiting for inspection", "")
			skipped := read(usageTestNow)
			require.Equal(t, &skip, skipped.Decision)
			require.Equal(t, original.State, skipped.State)
			require.Equal(t, original.Reasons, skipped.Reasons)
			require.Empty(t, upcoming(usageTestNow))

			apply("clear-review", original.Occurrence, garage.ServiceClear, "", "")
			require.Nil(t, read(usageTestNow).Decision)
			require.Len(t, upcoming(usageTestNow), 1)

			snooze := apply("snooze-review", original.Occurrence, garage.ServiceSnooze, "Inspection is scheduled", "2026-12-27")
			require.Equal(t, &snooze, read(usageTestNow).Decision)
			items := upcoming(usageTestNow)
			require.Len(t, items, 1)
			require.Len(t, items[0].Upcoming, 1)
			snoozed := items[0].Upcoming[0]
			require.False(t, snoozed.Actionable)
			require.Equal(t, &snooze, snoozed.Reasons[0].Decision)
			expiry := usageTestNow.AddDate(0, 0, 2)
			expired := read(expiry)
			require.Nil(t, expired.Decision)
			require.Equal(t, original.Occurrence, expired.Occurrence)
			require.Equal(t, original.Reasons, expired.Reasons)
			require.Nil(t, upcoming(expiry)[0].Upcoming[0].Reasons[0].Decision)

			_, err = g.SaveScheduleCondition(sc, item.ID, uuid.Nil, repo.ScheduleConditionUpdate{
				RequestKey: "unverified-review-observation", ScheduleConditionSettings: repo.ScheduleConditionSettings{
					Date: "2026-12-24", Signal: signal, IndicatedDue: true,
				},
			}, usageTestNow)
			require.NoError(t, err)
			ambiguous := read(usageTestNow)
			require.Equal(t, []string{"uncertain_measurement_chronology"}, ambiguous.Reasons)
			skipAmbiguous := apply("skip-ambiguous-review", ambiguous.Occurrence, garage.ServiceSkip, "Wait for verified evidence", "")
			require.Equal(t, &skipAmbiguous, read(usageTestNow).Decision)
			require.Empty(t, upcoming(usageTestNow))
			verified, err := g.SaveScheduleCondition(sc, item.ID, uuid.Nil, repo.ScheduleConditionUpdate{
				RequestKey: "verified-review-observation", ScheduleConditionSettings: repo.ScheduleConditionSettings{
					Date: scheduleEventDay, Signal: signal, Verified: true, IndicatedDue: true,
				},
			}, usageTestNow)
			require.NoError(t, err)
			fresh := read(usageTestNow)
			require.Equal(t, garage.ScheduleDue, fresh.State)
			require.Equal(t, verified.ID, fresh.Occurrence.ContextID)
			require.Nil(t, fresh.Decision)
			require.True(t, upcoming(usageTestNow)[0].Upcoming[0].Actionable)
		})
	}
}
