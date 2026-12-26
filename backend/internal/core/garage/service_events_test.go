package garage

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestServiceEventsDateZoneAndScopedCompletion(t *testing.T) {
	series := ServiceEventSeries{FirstDate: "2024-01-31", Repeat: &ServiceCalendarInterval{Months: 1}}
	for index, day := range []string{"2024-01-31", "2024-02-29", "2024-03-31"} {
		got, err := series.Date(index + 1)
		require.NoError(t, err)
		require.Equal(t, day, got)
	}
	rule := ServiceContextTask{
		RuleID: uuid.New(), RevisionID: uuid.New(), Phase: ServiceEventPreparation, Days: 1,
		Target: ServiceTarget{RoleID: uuid.New(), Operation: "brakes", Effect: testInspectEffect},
	}
	event := ServiceEventOccurrence{ID: uuid.New(), Date: "2026-12-27", TimeZone: "Pacific/Kiritimati"}
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	input := ServiceIntervalInputs{Today: "2026-12-27"}
	got, err := EvaluateServiceEventTask(rule, event, now, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.State)
	require.Equal(t, &ServiceDateRange{Earliest: testToday, Latest: "2026-12-27"}, got.Window)
	link := ServiceTaskCompletion{Occurrence: got.Occurrence, Service: confirmedWork(rule.Target, "2026-12-27"), Window: *got.Window}
	event.Date = "2027-01-15"
	event.Cancelled = true
	got, err = EvaluateServiceEventTask(rule, event, now, input, &link)
	require.NoError(t, err)
	require.Equal(t, ScheduleCompleted, got.State)
	require.Equal(t, link.Service.ID, got.CompletionID)
	link.Service.Target.RoleID = uuid.New()
	got, err = EvaluateServiceEventTask(rule, event, now, input, &link)
	require.NoError(t, err)
	require.Equal(t, ScheduleCancelled, got.State)
	link.Service.Target = rule.Target
	event.ID = uuid.New()
	got, err = EvaluateServiceEventTask(rule, event, now, input, &link)
	require.NoError(t, err)
	require.Equal(t, ScheduleCancelled, got.State)
}

func TestServiceEventSessionAndPostEvent(t *testing.T) {
	rule := ServiceContextTask{RuleID: uuid.New(), RevisionID: uuid.New(), Target: ServiceTarget{Operation: "wheels", Effect: testInspectEffect}, Phase: ServiceEventPreSession, Session: 2}
	event := ServiceEventOccurrence{ID: uuid.New(), Date: "2026-12-25", TimeZone: "UTC", Sessions: []ServiceSession{{Number: 1, Closed: true}, {Number: 2, Opened: true}}}
	now := time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)
	got, err := EvaluateServiceEventTask(rule, event, now, ServiceIntervalInputs{}, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	require.Nil(t, got.Window)
	event.Sessions[1].Closed = true
	got, err = EvaluateServiceEventTask(rule, event, now, ServiceIntervalInputs{}, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.State)
	event.CompletedOn = event.Date
	rule.Phase, rule.Session = ServiceEventPost, 0
	got, err = EvaluateServiceEventTask(rule, event, now, ServiceIntervalInputs{}, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	now = now.AddDate(0, 0, 1)
	got, err = EvaluateServiceEventTask(rule, event, now, ServiceIntervalInputs{}, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.State)
}

func TestServiceConditionUsesPostServiceEvidence(t *testing.T) {
	rule := ServiceConditionRule{
		ID: uuid.New(), RevisionID: uuid.New(), Target: ServiceTarget{RoleID: uuid.New(), Operation: "brake_pads", Effect: "replace"},
		Signal: "pad_thickness", Comparison: ServiceConditionMinimum, Threshold: "2", Unit: "mm",
	}
	old := ServiceConditionObservation{ID: uuid.New(), Target: rule.Target, Signal: rule.Signal, At: serviceDate("2026-11-10"), Value: "1.9", Unit: "mm", Verified: true}
	old.Target.Effect = testInspectEffect
	input := ServiceIntervalInputs{Today: testToday}
	got, err := EvaluateServiceCondition(rule, input, []ServiceConditionObservation{old})
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.State)
	key := got.Occurrence
	input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{key: {Occurrence: key, Kind: ServiceSkip}}
	work := confirmedWork(rule.Target, "2026-12-01")
	work.At.Visit = uuid.New()
	input.Completions = []ServiceCompletion{work}
	old.At = work.At
	got, err = EvaluateServiceCondition(rule, input, []ServiceConditionObservation{old})
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, got.State)
	require.Equal(t, []string{"unmeasured_condition"}, got.Reasons)
	fresh := old
	fresh.ID, fresh.Value, fresh.AfterService = uuid.New(), "2", true
	got, err = EvaluateServiceCondition(rule, input, []ServiceConditionObservation{old, fresh})
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	require.Equal(t, fresh.ID, got.Occurrence.ContextID)
	require.Nil(t, got.Decision)
	fresh.Value = "7"
	got, err = EvaluateServiceCondition(rule, input, []ServiceConditionObservation{old, fresh})
	require.NoError(t, err)
	require.Equal(t, ScheduleUpcoming, got.State)
}

func TestServiceConditionReviewKeepsDecisions(t *testing.T) {
	rule := ServiceConditionRule{ID: uuid.New(), RevisionID: uuid.New(), Target: ServiceTarget{Operation: "brakes", Effect: "inspect"},
		Signal: "condition", Comparison: ServiceConditionIndicator}
	day := "2026-12-01"
	unverified := ServiceConditionObservation{ID: uuid.New(), Signal: rule.Signal, At: serviceDate(day)}
	for _, tc := range []struct {
		name         string
		observations []ServiceConditionObservation
		completions  []ServiceCompletion
	}{
		{name: "unmeasured_condition"},
		{name: "uncertain_measurement_chronology", observations: []ServiceConditionObservation{unverified}},
		{name: "uncertain_service_chronology", completions: []ServiceCompletion{confirmedWork(rule.Target, day), confirmedWork(rule.Target, day)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := ServiceIntervalInputs{Today: testToday, Suppression: "plan_paused", Completions: tc.completions}
			before, err := EvaluateServiceCondition(rule, input, tc.observations)
			require.NoError(t, err)
			require.Equal(t, ScheduleReview, before.State)
			require.Equal(t, []string{tc.name}, before.Reasons)
			decision := ServiceOccurrenceDecision{Occurrence: before.Occurrence, Kind: ServiceSkip, Reason: "Waiting for evidence"}
			input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{before.Occurrence: decision}
			after, err := EvaluateServiceCondition(rule, input, tc.observations)
			require.NoError(t, err)
			before.Decision = &decision
			require.Equal(t, before, after)
		})
	}
}

func TestServiceStorageSuspendsRidingPromptsOnly(t *testing.T) {
	rule := ServiceContextTask{RuleID: uuid.New(), RevisionID: uuid.New(), Target: ServiceTarget{Operation: "ride_check", Effect: testInspectEffect}, Phase: ServicePreRide}
	storage := ServiceStoragePeriod{ID: uuid.New(), From: "2026-11-01"}
	input := ServiceIntervalInputs{Today: testToday}
	rideID := uuid.New()
	got, err := EvaluatePreRideTask(rule, rideID, ServiceSession{Opened: true}, &storage, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	require.Equal(t, "in_storage", got.Suppression)
	require.Nil(t, got.Window)
	interval := intervalFixture(ServiceRolling, uuid.Nil)
	input.Completions = []ServiceCompletion{confirmedWork(interval.Target, "2025-12-01")}
	status, err := EvaluateServiceInterval(interval, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, status.State)
	require.Empty(t, status.Suppression)

	rule.Phase = ServiceStorageReturn
	got, err = EvaluateServiceStorageTask(rule, storage, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleWaiting, got.State)
	storage.Return = input.Today
	got, err = EvaluateServiceStorageTask(rule, storage, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	link := ServiceTaskCompletion{Occurrence: got.Occurrence, Service: confirmedWork(rule.Target, input.Today), Window: *got.Window}
	next := ServiceStoragePeriod{ID: uuid.New(), From: "2027-11-01", Return: "2027-12-26"}
	input.Today = next.Return
	got, err = EvaluateServiceStorageTask(rule, next, input, &link)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	got, err = EvaluateServiceStorageTask(rule, storage, input, &link)
	require.NoError(t, err)
	require.Equal(t, ScheduleCompleted, got.State)
}
