package garage

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const testInspectEffect = "inspect"

func serviceDate(date string) ServicePoint { return dayPoint(date, 0) }

func intervalFixture(kind ServiceIntervalMode, role uuid.UUID) ServiceIntervalRule {
	return ServiceIntervalRule{
		ID: uuid.New(), RevisionID: uuid.New(), Mode: kind,
		Target:     ServiceTarget{RoleID: role, Operation: "engine_oil", Effect: "replace"},
		Subsequent: ServiceIntervalLimit{Calendar: &ServiceCalendarInterval{Months: 12}, LeadDays: 7},
	}
}

func confirmedWork(target ServiceTarget, date string) ServiceCompletion {
	return ServiceCompletion{ID: uuid.New(), Target: target, At: serviceDate(date), Verified: true}
}

func serviceMeterFixture(t *testing.T, dimension Dimension, mode MeterMode, lifetime bool, points ...UsageRecord) ServiceMeterHistory {
	t.Helper()
	history, err := ReplayUsage(dimension, mode, lifetime, uuid.New(), points, "2027-12-31")
	require.NoError(t, err)
	facts := ServiceMeterHistory{Usage: history, Observations: map[uuid.UUID]UsageObservation{}}
	for _, point := range points {
		facts.Observations[point.ID] = point.UsageObservation
	}
	return facts
}

func TestServiceIntervalConcurrentPlansAndCorrection(t *testing.T) {
	meter := uuid.New()
	oil := intervalFixture(ServiceRolling, uuid.New())
	oil.Subsequent.Usage = &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: "5000", Lead: "600"}
	personal := oil
	personal.ID, personal.RevisionID = uuid.New(), uuid.New()
	personal.Subsequent.Usage = &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: "6000"}
	readingAtWork := observation("2026-01-31", 1, "8000", "mi")
	latest := observation("2026-12-01", 1, "12482", "mi")
	facts := serviceMeterFixture(t, Distance, Counter, true, readingAtWork, latest)
	facts.AnnualRate = "16093.44"
	work := confirmedWork(oil.Target, readingAtWork.At.Date)
	work.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: readingAtWork.ID}}
	inspect := confirmedWork(oil.Target, "2026-12-20")
	inspect.Target.Effect = testInspectEffect
	otherRole := confirmedWork(oil.Target, "2026-12-23")
	otherRole.Target.RoleID = uuid.New()
	input := ServiceIntervalInputs{Today: testToday, Completions: []ServiceCompletion{otherRole, inspect, work}, Meters: map[uuid.UUID]ServiceMeterHistory{meter: facts}}
	factory, err := EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, work.ID, factory.BaselineID)
	require.Equal(t, "518", factory.Usage.Remaining)
	require.Equal(t, "4482", factory.Usage.Elapsed)
	require.Equal(t, "89.64", factory.Usage.Consumption)
	require.Equal(t, int64(329), factory.Calendar.Elapsed.Minimum)
	require.Equal(t, ScheduleDueSoon, factory.State)
	require.Equal(t, "2026-12-20", factory.Usage.ProjectedDueDate)
	require.Equal(t, int64(25), *factory.Usage.MeasurementAge)
	owner, err := EvaluateServiceInterval(personal, input)
	require.NoError(t, err)
	require.Equal(t, work.ID, owner.BaselineID)
	require.Equal(t, ScheduleUpcoming, owner.State)

	trackTask := ServiceContextTask{RuleID: uuid.New(), RevisionID: uuid.New(), Target: inspect.Target, Phase: ServiceEventPreparation, Days: 7}
	event := ServiceEventOccurrence{ID: uuid.New(), Date: "2026-12-26", TimeZone: "America/Chicago"}
	now := time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	track, err := EvaluateServiceEventTask(trackTask, event, now, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, track.State)

	input.Today = "2027-01-31"
	factory, err = EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, factory.State)
	require.Equal(t, ScheduleDue, factory.Calendar.State)
	input.Today = "2027-02-01"
	factory, err = EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, factory.Calendar.State)
	latest.RawValue = "13000"
	input.Meters[meter] = serviceMeterFixture(t, Distance, Counter, true, latest, readingAtWork)
	input.Today = testToday
	factory, err = EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, factory.Usage.State)
	require.Equal(t, "0", factory.Usage.Remaining)
	latest.RawValue = "13001"
	input.Meters[meter] = serviceMeterFixture(t, Distance, Counter, true, latest, readingAtWork)
	factory, err = EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, factory.Usage.State)
	event.Date = "2027-01-15"
	moved, err := EvaluateServiceEventTask(trackTask, event, now, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleUpcoming, moved.State)
	event.Cancelled = true
	cancelled, err := EvaluateServiceEventTask(trackTask, event, now, input, nil)
	require.NoError(t, err)
	require.Equal(t, ScheduleCancelled, cancelled.State)
	afterEvent, err := EvaluateServiceInterval(oil, input)
	require.NoError(t, err)
	require.Equal(t, factory, afterEvent)
}

func TestServiceIntervalCalendarBoundsAndOrder(t *testing.T) {
	rule := intervalFixture(ServiceRolling, uuid.Nil)
	rule.Subsequent.Calendar.Months = 1
	rule.Subsequent.LeadDays = 0
	fromHistory := confirmedWork(rule.Target, "2024-01-30")
	fromHistory.At.Dates.Latest = "2024-02-02"
	input := ServiceIntervalInputs{Completions: []ServiceCompletion{fromHistory}}
	for day, state := range map[string]ScheduleState{
		"2024-02-28": ScheduleUpcoming, "2024-02-29": ScheduleReview,
		"2024-03-01": ScheduleReview, "2024-03-02": ScheduleDue, "2024-03-03": ScheduleOverdue,
	} {
		input.Today = day
		got, err := EvaluateServiceInterval(rule, input)
		require.NoError(t, err)
		require.Equal(t, state, got.State, day)
		require.Equal(t, &ServiceDateRange{Earliest: "2024-02-29", Latest: "2024-03-02"}, got.Calendar.Due)
	}
	exact := confirmedWork(rule.Target, "2024-02-01")
	input.Completions = append(input.Completions, exact)
	got, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, got.State)
	require.Nil(t, got.Calendar)
	newer := confirmedWork(rule.Target, "2024-02-03")
	input.Completions = append(input.Completions, newer)
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, newer.ID, got.BaselineID)

	input.Completions = []ServiceCompletion{newer, confirmedWork(rule.Target, "2024-02-03")}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, got.State)
	input.Completions[0].At.Order, input.Completions[1].At.Order = 2, 1
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, newer.ID, got.BaselineID)
}

func TestServiceIntervalMissingBaselineAndMeterGap(t *testing.T) {
	rule := intervalFixture(ServiceRolling, uuid.Nil)
	meter := uuid.New()
	rule.Subsequent.Usage = &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: "5000"}
	baselineReading := observation("2026-02-01", 1, "8000", "mi")
	before := observation("2026-07-01", 1, "13500", "mi")
	replacement := observation("2026-08-01", 1, "28", "mi")
	replacement.Transition = &CounterTransition{Kind: Replacement, Unit: "mi"}
	work := confirmedWork(rule.Target, baselineReading.At.Date)
	work.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: baselineReading.ID}}
	input := ServiceIntervalInputs{Today: testToday, Completions: []ServiceCompletion{work}, Meters: map[uuid.UUID]ServiceMeterHistory{
		meter: serviceMeterFixture(t, Distance, Counter, true, baselineReading, before, replacement),
	}}
	got, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.Usage.State)
	require.True(t, got.Usage.LowerBound)
	require.Equal(t, "5500", got.Usage.Elapsed)
	require.Empty(t, got.Usage.Remaining)

	before.RawValue = "12500"
	input.Meters[meter] = serviceMeterFixture(t, Distance, Counter, true, baselineReading, before, replacement)
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, got.State)
	require.Equal(t, "4500", got.Usage.Elapsed)
	missing := confirmedWork(rule.Target, "2026-09-01")
	input.Completions = append(input.Completions, missing)
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, missing.ID, got.BaselineID)
	require.Equal(t, "missing_service_reading", got.Usage.Reason)
	require.Equal(t, "2027-09-01", got.Calendar.Due.Earliest)
	require.Empty(t, got.Usage.Elapsed)

	input.Completions = []ServiceCompletion{work}
	rule.Start = &ServiceStartingBaseline{ID: uuid.New(), At: serviceDate("2026-03-01"), Phase: ServicePhaseSubsequent}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, rule.Start.ID, got.BaselineID)
	require.Equal(t, ScheduleReview, got.Usage.State)

	rule.Start.At = ServicePoint{}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, work.ID, got.BaselineID)
	require.Equal(t, "2027-02-01", got.Calendar.Due.Earliest)
}

func TestUndatedLifetimeBaselineSurvivesOlderBackfill(t *testing.T) {
	meter := uuid.New()
	rule := intervalFixture(ServiceRolling, uuid.Nil)
	rule.Subsequent = ServiceIntervalLimit{Usage: &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: "5000"}}
	lifetime, err := NormalizeQuantity("50000", "mi", Distance)
	require.NoError(t, err)
	rule.Start = &ServiceStartingBaseline{ID: uuid.New(), Usage: map[uuid.UUID]ServiceUsageAnchor{meter: {Lifetime: lifetime}}}
	older := observation("2019-06-01", 1, "30000", "mi")
	later := observation("2026-11-01", 1, "51000", "mi")
	current := observation("2026-12-01", 1, "52000", "mi")
	input := ServiceIntervalInputs{Today: testToday, Meters: map[uuid.UUID]ServiceMeterHistory{
		meter: serviceMeterFixture(t, Distance, Counter, true, older, later, current),
	}}
	before, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleUpcoming, before.State)
	require.Equal(t, "3000", before.Usage.Remaining)

	backfill := confirmedWork(rule.Target, older.At.Date)
	backfill.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: older.ID}}
	input.Completions = []ServiceCompletion{backfill}
	after, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, before, after)

	newService := confirmedWork(rule.Target, later.At.Date)
	newService.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: later.ID}}
	input.Completions = []ServiceCompletion{newService, backfill}
	after, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, newService.ID, after.BaselineID)
	require.Equal(t, "4000", after.Usage.Remaining)

	input.Completions = []ServiceCompletion{confirmedWork(rule.Target, later.At.Date)}
	after, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, after.State)
	require.True(t, after.Unresolved)

	// A counter gap can make a reading's lifetime coordinate uncertain.
	replacement := observation("2020-01-01", 1, "0", "mi")
	replacement.Transition = &CounterTransition{Kind: Replacement, Unit: "mi"}
	unknownLifetime := observation(later.At.Date, 1, "55000", "mi")
	input.Meters[meter] = serviceMeterFixture(t, Distance, Counter, true, older, replacement, unknownLifetime)
	newService.Usage[meter] = ServiceUsageAnchor{ReadingID: unknownLifetime.ID}
	input.Completions = []ServiceCompletion{newService, backfill}
	after, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleReview, after.State)
	require.True(t, after.Unresolved)
}

func TestServiceChronologyThroughUndatedLifetimeBaseline(t *testing.T) {
	for _, tc := range []struct {
		name, starting, measured, current, threshold string
		readingDate, undatedUsageDate                string
		mode                                         ServiceIntervalMode
		calendar                                     bool
		firstSlot, wantSlot                          int
		wantDue, wantRemaining                       string
		useStart                                     bool
	}{
		{
			name: "later work without a reading resets calendar", mode: ServiceRolling, calendar: true,
			starting: "50000", measured: "51000", current: "56000", threshold: "5000",
			readingDate: "2025-01-10", undatedUsageDate: "2025-06-01", wantDue: "2026-06-01", wantSlot: 1,
		},
		{
			name: "same-day order can prove a later date reset", mode: ServiceRolling, calendar: true,
			starting: "50000", measured: "51000", current: "56000", threshold: "5000",
			readingDate: "2025-06-01", undatedUsageDate: "2025-06-01", wantDue: "2026-06-01", wantSlot: 1,
		},
		{
			name: "older work without a reading leaves starting usage intact", mode: ServiceRolling,
			starting: "50000", measured: "30000", current: "56000", threshold: "5000",
			readingDate: "2019-06-01", undatedUsageDate: "2018-06-01", wantRemaining: "-1000", wantSlot: 1, useStart: true,
		},
		{
			name: "later work without a reading keeps fixed milestone actionable", mode: ServiceFixed, firstSlot: 2,
			starting: "120000", measured: "125000", current: "185000", threshold: "60000",
			readingDate: "2025-01-10", undatedUsageDate: "2025-06-01", wantRemaining: "-5000", wantSlot: 3,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meter := uuid.New()
			rule := intervalFixture(tc.mode, uuid.Nil)
			rule.Subsequent.Usage = &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: tc.threshold}
			if !tc.calendar {
				rule.Subsequent.Calendar, rule.Subsequent.LeadDays = nil, 0
			}
			rule.FixedFirstSlot = tc.firstSlot
			lifetime, err := NormalizeQuantity(tc.starting, "mi", Distance)
			require.NoError(t, err)
			rule.Start = &ServiceStartingBaseline{ID: uuid.New(), Usage: map[uuid.UUID]ServiceUsageAnchor{meter: {Lifetime: lifetime}}}
			reading := observation(tc.readingDate, 1, tc.measured, "mi")
			current := observation("2026-12-01", 1, tc.current, "mi")
			witness := confirmedWork(rule.Target, tc.readingDate)
			witness.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: reading.ID}}
			withoutReading := confirmedWork(rule.Target, tc.undatedUsageDate)
			if tc.readingDate == tc.undatedUsageDate {
				witness.At.Order, witness.At.OrderMeter = 1, meter
				withoutReading.At.Order, withoutReading.At.OrderMeter = 2, meter
			}
			input := ServiceIntervalInputs{Today: testToday, Completions: []ServiceCompletion{withoutReading, witness}, Meters: map[uuid.UUID]ServiceMeterHistory{
				meter: serviceMeterFixture(t, Distance, Counter, true, reading, current),
			}}
			wantID := withoutReading.ID
			if tc.useStart {
				wantID = rule.Start.ID
			}
			got, err := EvaluateServiceInterval(rule, input)
			require.NoError(t, err)
			require.Equal(t, ScheduleOverdue, got.State)
			require.Equal(t, wantID, got.BaselineID)
			require.Equal(t, tc.wantSlot, got.Occurrence.Slot)
			require.Equal(t, tc.wantRemaining, got.Usage.Remaining)
			if tc.calendar {
				require.Equal(t, tc.wantDue, got.Calendar.Due.Earliest)
				require.Equal(t, "missing_service_reading", got.Usage.Reason)
				require.Empty(t, got.Usage.Elapsed)
			}
			input.Completions[0], input.Completions[1] = input.Completions[1], input.Completions[0]
			reordered, err := EvaluateServiceInterval(rule, input)
			require.NoError(t, err)
			require.Equal(t, got, reordered)
		})
	}
}

func TestServiceIntervalTripHistory(t *testing.T) {
	trip := func(start, end UsagePoint, amount string) UsageRecord {
		return UsageRecord{ID: uuid.New(), UsageObservation: UsageObservation{At: end, TripStart: &start, RawValue: amount, Unit: "km"}}
	}
	prior := trip(at("2026-01-02", 1), at("2026-01-02", 2), "30")
	overlap := trip(at("2026-01-03", 1), at("2026-01-04", 1), "9")
	after := trip(at("2026-01-05", 1), at("2026-01-05", 2), "12")
	rule := intervalFixture(ServiceRolling, uuid.Nil)
	meter := uuid.New()
	rule.Subsequent = ServiceIntervalLimit{Usage: &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "km", Amount: "15", Lead: "4"}}
	work := confirmedWork(rule.Target, "2026-01-03")
	input := ServiceIntervalInputs{Today: "2026-01-05", Completions: []ServiceCompletion{work}, Meters: map[uuid.UUID]ServiceMeterHistory{
		meter: serviceMeterFixture(t, Distance, Trips, false, prior, overlap, after),
	}}
	got, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "12", got.Usage.Elapsed)
	require.Equal(t, ScheduleReview, got.State)
	require.True(t, got.Usage.LowerBound)
	rule.Subsequent.Usage.Amount, rule.Subsequent.Usage.Lead = "12", "0"
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	rule.Mode = ServiceFixed
	rule.FixedFirstSlot = 1
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "unknown_lifetime_usage", got.Usage.Reason)
}

func TestServiceFixedSlotsAndDecisionRevision(t *testing.T) {
	rule := intervalFixture(ServiceFixed, uuid.Nil)
	meter := uuid.New()
	rule.Subsequent = ServiceIntervalLimit{Usage: &ServiceUsageLimit{MeterID: meter, Dimension: Distance, Unit: "mi", Amount: "60000"}}
	atAdoption := observation("2026-01-01", 1, "185000", "mi")
	input := ServiceIntervalInputs{Today: "2026-01-01", Meters: map[uuid.UUID]ServiceMeterHistory{
		meter: serviceMeterFixture(t, Distance, Counter, true, atAdoption),
	}}
	var err error
	rule.FixedFirstSlot, err = FirstLiveServiceSlot(rule, input)
	require.NoError(t, err)
	require.Equal(t, 3, rule.FixedFirstSlot)
	got, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, got.State)
	require.Equal(t, "180000", got.Usage.Threshold)
	key := got.Occurrence
	input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{key: {Occurrence: key, Kind: ServiceSkip, Reason: "owner decision"}}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, []ServiceOccurrenceKey{key}, got.Skipped)
	require.Equal(t, "240000", got.Usage.Threshold)
	rule.RevisionID = uuid.New()
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Empty(t, got.Skipped)

	late := observation("2026-10-01", 1, "302000", "mi")
	work := confirmedWork(rule.Target, late.At.Date)
	work.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {ReadingID: late.ID}}
	input.Today, input.Completions = late.At.Date, []ServiceCompletion{work}
	input.Meters[meter] = serviceMeterFixture(t, Distance, Counter, true, atAdoption, late)
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "360000", got.Usage.Threshold)
	require.Equal(t, []ServiceSlotRange{{First: 3, Last: 4}}, got.Missed)
	biased := confirmedWork(rule.Target, "2026-09-01")
	// A verified lifetime value carries the meter's normalized units.
	biased.Usage = map[uuid.UUID]ServiceUsageAnchor{meter: {Lifetime: "479584.512"}}
	input.Completions = []ServiceCompletion{biased}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, 5, got.Occurrence.Slot)
	rule.FixedEarlyUse = "2500"
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, 6, got.Occurrence.Slot)
}

func TestUndeterminedIntervalDecisionDoesNotSkipEstablishedSlot(t *testing.T) {
	for _, mode := range []ServiceIntervalMode{ServiceRolling, ServiceFixed} {
		t.Run(string(mode), func(t *testing.T) {
			rule := intervalFixture(mode, uuid.Nil)
			rule.Start = &ServiceStartingBaseline{ID: rule.RevisionID, At: serviceDate("2026-01-01"), Phase: ServicePhaseSubsequent}
			rule.FixedFirstSlot = 1
			work := confirmedWork(rule.Target, "2026-01-15")
			input := ServiceIntervalInputs{Today: testToday, Completions: []ServiceCompletion{work, confirmedWork(rule.Target, "2026-01-15")}}
			unknown, err := EvaluateServiceInterval(rule, input)
			require.NoError(t, err)
			require.Equal(t, ScheduleReview, unknown.State)
			decision := ServiceOccurrenceDecision{Occurrence: unknown.Occurrence, Kind: ServiceSkip, Reason: "Resolve the service date"}
			input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{unknown.Occurrence: decision}
			skipped, err := EvaluateServiceInterval(rule, input)
			require.NoError(t, err)
			require.Equal(t, &decision, skipped.Decision)
			require.Empty(t, skipped.Skipped)
			input.Completions = []ServiceCompletion{work}
			confirmed, err := EvaluateServiceInterval(rule, input)
			require.NoError(t, err)
			require.Equal(t, 1, confirmed.Occurrence.Slot)
			require.Empty(t, confirmed.Skipped)
			require.Nil(t, confirmed.Decision)
			require.NotEqual(t, skipped.Occurrence, confirmed.Occurrence)
			grouped := UpcomingService([]ServicePlanProgress{
				{PlanID: uuid.New(), ServiceIntervalProgress: unknown},
				{PlanID: uuid.New(), ServiceIntervalProgress: confirmed},
			})
			require.Len(t, grouped, 1)
			require.Len(t, grouped[0].Reasons, 2)
		})
	}
}

func TestServiceIntervalInitialUsedAndSkip(t *testing.T) {
	rule := intervalFixture(ServiceRolling, uuid.Nil)
	rule.Initial = &ServiceIntervalLimit{Calendar: &ServiceCalendarInterval{Months: 1}}
	rule.Start = &ServiceStartingBaseline{ID: uuid.New(), At: serviceDate("2024-01-31")}
	input := ServiceIntervalInputs{Today: "2024-02-29"}
	got, err := EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, []string{"unknown_service_interval_phase"}, got.Reasons)
	rule.Start.Phase = ServicePhaseInitial
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleDue, got.State)
	key := got.Occurrence
	input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{key: {Occurrence: key, Kind: ServiceSkip}}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "2025-02-28", got.Calendar.Due.Earliest)
	rule.RevisionID = uuid.New()
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "2024-02-29", got.Calendar.Due.Earliest)
	input.Completions = []ServiceCompletion{confirmedWork(rule.Target, "2024-02-14")}
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, "2025-02-14", got.Calendar.Due.Earliest)

	rule.Mode, rule.Initial = ServiceOnce, nil
	rule.Start.Phase = ServicePhaseSubsequent
	input.Completions = nil
	got, err = EvaluateServiceInterval(rule, input)
	require.NoError(t, err)
	require.Equal(t, []string{"unknown_initial_service"}, got.Reasons)
}

func TestUpcomingServiceKeepsIndependentPlanDecisionsAndTargets(t *testing.T) {
	factory := intervalFixture(ServiceRolling, uuid.New())
	personal := factory
	personal.ID, personal.RevisionID = uuid.New(), uuid.New()
	work := confirmedWork(factory.Target, "2025-12-20")
	input := ServiceIntervalInputs{Today: testToday, Completions: []ServiceCompletion{work}}
	factoryStatus, err := EvaluateServiceInterval(factory, input)
	require.NoError(t, err)
	personalStatus, err := EvaluateServiceInterval(personal, input)
	require.NoError(t, err)
	key := personalStatus.Occurrence
	input.Decisions = map[ServiceOccurrenceKey]ServiceOccurrenceDecision{
		key: {Occurrence: key, Kind: ServiceSnooze, UntilDate: "2027-01-10"},
	}
	personalStatus, err = EvaluateServiceInterval(personal, input)
	require.NoError(t, err)
	require.Equal(t, ScheduleOverdue, personalStatus.State)
	require.NotNil(t, personalStatus.Decision)
	track := factoryStatus
	track.Occurrence.ContextID, track.Occurrence.Phase = uuid.New(), string(ServiceEventPreparation)
	filter := factoryStatus
	filter.Target.Operation = "oil_filter"
	factoryPlan, personalPlan, trackPlan := uuid.New(), uuid.New(), uuid.New()
	groups := UpcomingService([]ServicePlanProgress{
		{PlanID: personalPlan, ServiceIntervalProgress: personalStatus},
		{PlanID: factoryPlan, ServiceIntervalProgress: factoryStatus},
		{PlanID: trackPlan, ServiceIntervalProgress: track},
		{PlanID: factoryPlan, ServiceIntervalProgress: filter},
	})
	require.Len(t, groups, 3)
	require.Len(t, groups[0].Reasons, 2)
	require.True(t, groups[0].Actionable)
	require.Equal(t, "2026-12-20", groups[0].EarliestDue)
	require.Equal(t, ServiceSnooze, groups[0].Reasons[0].Decision.Kind)
	snoozed := UpcomingService([]ServicePlanProgress{{PlanID: personalPlan, ServiceIntervalProgress: personalStatus}})
	require.Len(t, snoozed, 1)
	require.False(t, snoozed[0].Actionable)
	require.Equal(t, ScheduleOverdue, snoozed[0].State)
}

// Two inspections are the same work, so they share a group.
func TestUpcomingServiceListsTheEarliestDeadlineFirst(t *testing.T) {
	service := func(name string, state ScheduleState, due string) ServicePlanProgress {
		progress := ServicePlanProgress{RuleName: name}
		progress.State = state
		if due != "" {
			progress.Calendar = &ServiceCalendarProgress{Due: &ServiceDateRange{Earliest: due, Latest: due}}
		}
		return progress
	}
	groups := UpcomingService([]ServicePlanProgress{
		service("soon", ScheduleDueSoon, "2027-01-09"),
		service("by usage", ScheduleOverdue, ""),
		service("late", ScheduleOverdue, "2026-12-20"),
		service("latest", ScheduleOverdue, "2026-10-21"),
	})
	require.Len(t, groups, 1)
	var names []string
	for _, reason := range groups[0].Reasons {
		names = append(names, reason.RuleName)
	}
	require.Equal(t, []string{"latest", "late", "by usage", "soon"}, names)
}
