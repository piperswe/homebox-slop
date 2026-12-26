package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
)

func checkWheelUpgradeClaims(t *testing.T, driver string) {
	t.Helper()
	const lastReminderMigration = 20261231000010
	var scope Context
	var claims []*ent.GarageDelivery
	var deadlines []*ent.GarageDeadline
	f := newGarageFixtureFrom(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), lastReminderMigration, func(before garageFixture) {
		sc, host := usageFixture(t, before)
		scope = sc
		_, destination := setupReleaseReminder(t, before, scope, host.ID)
		deadlines = seedWheelUpgradeDeadlines(t, before.client, scope, host.ID)
		for _, deadline := range deadlines {
			claim, err := before.client.GarageDelivery.Create().SetDeadlineID(deadline.ID).SetDestinationID(destination.DestinationID).
				SetStage(garagedelivery.StageDue).SetState(garagedelivery.StateSending).SetAttempts(2).
				SetClaimToken(uuid.New()).SetNextAt(usageTestNow.Add(time.Hour)).Save(scope)
			require.NoError(t, err)
			claims = append(claims, claim)
		}
	})
	for i, original := range deadlines {
		got, err := f.client.GarageDeadline.Get(scope, original.ID)
		require.NoError(t, err)
		require.Equal(t, original.OccurrenceKey, got.OccurrenceKey)
		require.Equal(t, original.QuietThroughStage, got.QuietThroughStage)
		require.Equal(t, original.ScheduleRevisionID, got.ScheduleRevisionID)
		require.Equal(t, original.ConditionReportID, got.ConditionReportID)
		require.Equal(t, original.ContextID, got.ContextID)
		require.Equal(t, original.BaselineLineID, got.BaselineLineID)
		require.Equal(t, original.StartingBaseline, got.StartingBaseline)
		require.Equal(t, original.AppointmentID, got.AppointmentID)
		require.Nil(t, got.WheelMeasurementID)
		previous := claims[i]
		delivery, err := f.client.GarageDelivery.Get(scope, previous.ID)
		require.NoError(t, err)
		require.Equal(t, previous.DeadlineID, delivery.DeadlineID)
		require.Equal(t, previous.DestinationID, delivery.DestinationID)
		require.Equal(t, previous.Stage, delivery.Stage)
		require.Equal(t, previous.State, delivery.State)
		require.Equal(t, previous.Attempts, delivery.Attempts)
		require.Equal(t, previous.ClaimToken, delivery.ClaimToken)
		require.True(t, previous.NextAt.Equal(*delivery.NextAt))
	}
}

func seedWheelUpgradeDeadlines(t *testing.T, db *ent.Client, scope Context, item uuid.UUID) []*ent.GarageDeadline {
	t.Helper()
	const date = "2025-08-01"
	plan, err := db.SchedulePlan.Create().SetEntityID(item).SetName("Existing reminder plan").SetBasis("preventive").Save(scope)
	require.NoError(t, err)
	rule, err := db.ScheduleRule.Create().SetPlanID(plan.ID).Save(scope)
	require.NoError(t, err)
	revision, err := db.ScheduleRuleRevision.Create().SetRuleID(rule.ID).SetRevision(1).SetName("Tire report").
		SetOperationKey("tire.replace").SetOperationRevision(1).SetEffect("component_replaced").SetMode("condition").Save(scope)
	require.NoError(t, err)
	report, err := db.ScheduleConditionReport.Create().SetEntityID(item).SetSignal("tread_depth").SetDate(date).Save(scope)
	require.NoError(t, err)
	prior, err := db.HistoricalEvent.Create().SetGroupID(scope.GID).SetEntityID(item).SetTitle("Existing tire replacement").
		SetPrecision("day").SetDateFrom(date).SetDateTo(date).SetPayer(testServiceCurrentOwner).SetCostKind("unknown").
		SetConfidence("verified").SetProvenance("service_book").Save(scope)
	require.NoError(t, err)
	line, err := db.ServiceLine.Create().SetHistoricalEventID(prior.ID).SetLineOrder(0).
		SetOperationKey(revision.OperationKey).SetOperationRevision(revision.OperationRevision).
		SetDefinition("{}").SetAnswers("{}").SetAction("replace").SetCategory("wheels").SetEffect(revision.Effect).Save(scope)
	require.NoError(t, err)
	context, err := db.ScheduleContext.Create().SetEntityID(item).SetKind("ride").SetName("Existing ride").SetDate(date).SetTimeZone("UTC").Save(scope)
	require.NoError(t, err)
	entry, err := db.MaintenanceEntry.Create().SetEntityID(item).SetName("Existing booking").Save(scope)
	require.NoError(t, err)
	booking, err := db.ServiceAppointment.Create().SetEntityID(item).SetEntryID(entry.ID).Save(scope)
	require.NoError(t, err)
	writes := []*ent.GarageDeadlineCreate{
		db.GarageDeadline.Create().SetOccurrenceKey("prior-condition").SetScheduleRevisionID(revision.ID).SetSlot(1).
			SetPhase("condition").SetConditionReportID(report.ID).SetBaselineLineID(line.ID),
		db.GarageDeadline.Create().SetOccurrenceKey("prior-baseline").SetScheduleRevisionID(revision.ID).SetSlot(2).SetStartingBaseline(true),
		db.GarageDeadline.Create().SetOccurrenceKey("prior-context").SetScheduleRevisionID(revision.ID).SetSlot(1).
			SetPhase("pre_ride").SetContextID(context.ID),
		db.GarageDeadline.Create().SetOccurrenceKey("prior-booking").SetAppointmentID(booking.ID),
	}
	deadlines := make([]*ent.GarageDeadline, 0, len(writes))
	for _, write := range writes {
		deadline, err := write.SetEntityID(item).SetQuietThroughStage("approaching").Save(scope)
		require.NoError(t, err)
		deadlines = append(deadlines, deadline)
	}
	return deadlines
}
