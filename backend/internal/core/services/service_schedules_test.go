package services

import (
	"context"

	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	serviceMigrationID    = 20261231000007
	scheduleOil           = "engine_oil.replace"
	scheduleTestPayer     = "current_owner"
	scheduleTestCost      = "unknown"
	scheduleEventDay      = "2026-12-25"
	scheduleInspectKey    = "vehicle.inspect"
	scheduleInspectEffect = "inspection_recorded"
	scheduleTestZone      = "America/Chicago"
	scheduleTestTrack     = "track"
	scheduleBaseline      = "Corrected starting reading"
)

func TestServiceScheduleDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var item repo.EntityOut
			var meter repo.MeterSummary
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), serviceMigrationID, func(f garageFixture) {
				sc, item = usageFixture(t, f)
				meter = seedScheduleVisit(t, f, sc, item.ID)
			})
			verifyScheduleCalculation(t, f, sc, item.ID, meter)
			correctScheduleBaseline(t, f, sc, item.ID, meter.ID)
			context := createScheduleEventWithCompletion(t, f, sc, item.ID)
			verifyScheduleArchive(t, f, sc, item, context)
			require.ErrorIs(t, f.repos.Entities.DeleteByGroup(sc, sc.GID, item.ID), repo.ErrGarageDelete)
			preview, err := f.repos.Entities.DeletionPreview(sc, sc.GID, item.ID)
			require.NoError(t, err)
			require.Equal(t, 3, preview.SchedulePlans)
			require.Equal(t, 2, preview.ScheduleContexts)
			verifyCancelledScheduleTasks(t, f, sc, item.ID)
			verifySupersededChecklistStaysRemoved(t, f, sc, item.ID)
			verifyInactiveScheduleDeletes(t, f, sc, item.ID)
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
		})
	}
}

func verifySupersededChecklistStaysRemoved(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	const firstDay = "2026-12-24"
	firstNow := usageTestNow.Add(-24 * time.Hour)
	plan, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Corrected ride checklist", Basis: garage.ServicePlanPreventive, Enabled: true}, RequestKey: "corrected-plan",
	}, firstNow)
	require.NoError(t, err)
	definition := repo.ScheduleRuleDefinition{Name: "Initial ride check", Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
		OperationRevision: 1, Mode: string(garage.ServicePreRide), Confirmed: true}
	rule, err := g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: definition, RequestKey: "original-ride-rule"}, firstNow)
	require.NoError(t, err)
	ride, err := g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "old-ride", ScheduleContextSettings: repo.ScheduleContextSettings{
		Kind: "ride", Name: "Ride after inspection", Date: firstDay, TimeZone: scheduleTestZone, SessionCount: 1, SessionsOpened: 1,
	}}, firstNow)
	require.NoError(t, err)
	visit := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "wrong-ride-visit"}, Title: "First ride inspection", Date: firstDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
	}
	first, err := g.SaveServiceVisit(sc, item, uuid.Nil, visit, false, firstNow)
	require.NoError(t, err)
	status := findScheduleTask(t, g, sc, item, ride.ID, garage.ServicePreRide, 0)
	firstLink, err := g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
		Occurrence: status.Occurrence, ServiceLineID: first.Lines[0].ID, RequestKey: "first-ride-link",
	}, firstNow)
	require.NoError(t, err)
	definition.Name = "Renamed ride check"
	_, err = g.SaveScheduleRule(sc, item, plan.ID, rule.ID, repo.ScheduleRuleUpdate{
		ScheduleRuleDefinition: definition, RequestKey: "renamed-ride-rule", ExpectedRevision: 1,
	}, usageTestNow)
	require.NoError(t, err)
	status = findScheduleTask(t, g, sc, item, ride.ID, garage.ServicePreRide, 0)
	require.Equal(t, garage.ScheduleCompleted, status.State)
	require.Equal(t, firstLink.ID, status.ChecklistLinkID)
	visit.RequestKey, visit.Date = "correct-ride-visit", scheduleEventDay
	actual, err := g.SaveServiceVisit(sc, item, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	link, err := g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
		Occurrence: status.Occurrence, ServiceLineID: actual.Lines[0].ID, ExpectedLink: &firstLink.ID, RequestKey: "correct-ride-link",
	}, usageTestNow)
	require.NoError(t, err)
	status = findScheduleTask(t, g, sc, item, ride.ID, garage.ServicePreRide, 0)
	require.Equal(t, link.ID, status.ChecklistLinkID)
	require.NoError(t, g.DeleteServiceVisit(sc, item, actual.ID, repo.ServiceCommand{RequestKey: "delete-corrected-ride-visit", ExpectedRevision: actual.Revision}, usageTestNow))
	status = findScheduleTask(t, g, sc, item, ride.ID, garage.ServicePreRide, 0)
	require.Equal(t, garage.ScheduleDue, status.State)
	require.Equal(t, uuid.Nil, status.ChecklistLinkID)
	require.Equal(t, uuid.Nil, status.CompletionID)
	_, err = g.ServiceVisit(sc, item, first.ID)
	require.NoError(t, err)
}

func verifyCancelledScheduleTasks(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	plan, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Ride and storage checks", Basis: garage.ServicePlanPreventive, Enabled: true}, RequestKey: "ride-storage-plan",
	}, usageTestNow)
	require.NoError(t, err)
	visit, err := g.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "ride-storage-check"}, Title: "Check before use", Date: scheduleEventDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
	for _, fixture := range []struct {
		context repo.ScheduleContextSettings
		phase   garage.ServiceTaskPhase
	}{
		{repo.ScheduleContextSettings{Kind: "ride", Name: "Ride", Date: scheduleEventDay, TimeZone: scheduleTestZone, SessionCount: 1, SessionsOpened: 1}, garage.ServicePreRide},
		{repo.ScheduleContextSettings{Kind: "storage", Name: "Storage", Date: scheduleEventDay, TimeZone: scheduleTestZone}, garage.ServiceStoragePrep},
	} {
		kind := fixture.context.Kind
		_, err := g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{RequestKey: "check-" + kind, ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: fixture.context.Name, Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
			OperationRevision: 1, Mode: string(fixture.phase), Confirmed: true,
		}}, usageTestNow)
		require.NoError(t, err)
		period, err := g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "add-" + kind, ScheduleContextSettings: fixture.context}, usageTestNow)
		require.NoError(t, err)
		status := findScheduleTask(t, g, sc, item, period.ID, fixture.phase, 0)
		_, err = g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
			Occurrence: status.Occurrence, ServiceLineID: visit.Lines[0].ID, RequestKey: "link-" + kind,
		}, usageTestNow)
		require.NoError(t, err)
		fixture.context.Cancelled = true
		_, err = g.SaveScheduleContext(sc, item, period.ID, repo.ScheduleContextUpdate{
			RequestKey: "cancel-" + kind, ScheduleContextSettings: fixture.context, ExpectedRevision: 1,
		}, usageTestNow)
		require.NoError(t, err)
		status = findScheduleTask(t, g, sc, item, period.ID, fixture.phase, 0)
		require.Equal(t, garage.ScheduleCompleted, status.State)
	}
	_, err = g.SaveServiceVisit(sc, item, visit.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "correct-cancelled-check", ExpectedRevision: visit.Revision},
		EditFields:     map[string]bool{"date": true}, Date: "2026-12-01",
	}, false, usageTestNow)
	require.NoError(t, err)
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	count := 0
	for _, status := range snapshot.Statuses {
		if status.PlanID == plan.ID {
			require.Equal(t, garage.ScheduleCancelled, status.State)
			require.NotEqual(t, uuid.Nil, status.ChecklistLinkID)
			require.Equal(t, uuid.Nil, status.CompletionID)
			count++
		}
	}
	require.Equal(t, 2, count)
	for _, work := range snapshot.Upcoming {
		require.NotContains(t, []string{string(garage.ServicePreRide), string(garage.ServiceStoragePrep)}, work.Phase)
	}
}

func correctScheduleBaseline(t *testing.T, f garageFixture, sc Context, item, meter uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	before, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	change := testCounterReading(item, meter, "2026-06-01", "125", "h", "starting-reading")
	reading, err := g.RecordReading(sc, change, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item, before.Plans[0].ID, uuid.Nil, repo.ScheduleRuleUpdate{
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: scheduleBaseline, Target: garage.ServiceTarget{Operation: scheduleOil, Effect: "fluid_exchanged"}, OperationRevision: 1,
			Mode: "rolling", Confirmed: true, Limits: []repo.ScheduleLimitSettings{
				{Variant: "subsequent", Months: 12, MeterID: &meter, Unit: "h", Amount: "50", BaselineReading: &reading.ID},
			},
		}, RequestKey: "rule-with-starting-reading",
	}, usageTestNow)
	require.NoError(t, err)
	change.ReadingID, change.Update.ExpectedRevision = reading.ID, reading.Revision
	change.Update.RequestKey, change.Update.Reason, change.Update.At.Date = "move-starting-reading", "Correct date from service book", "2026-06-02"
	_, err = g.RecordReading(sc, change, usageTestNow)
	require.NoError(t, err)
	after, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	for _, status := range after.Statuses {
		if status.RuleName == scheduleBaseline {
			require.Equal(t, "2026-06-01", status.Baseline.Earliest)
			require.Equal(t, garage.ScheduleReview, status.Usage.State)
			return
		}
	}
	t.Fatal("corrected starting reading rule was not returned")
}

func verifyInactiveScheduleDeletes(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item, repo.EntityPatch{Archived: new(true)}))
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	require.False(t, snapshot.CanWrite)
	plan, event, condition := snapshot.Plans[0], snapshot.Contexts[0], snapshot.Conditions[0]
	_, err = g.DeleteSchedulePlan(sc, item, plan.ID, repo.ScheduleDelete{ExpectedRevision: plan.Revision, RequestKey: "inactive-plan-delete"}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrVehicleIneligible)
	_, err = g.DeleteScheduleContext(sc, item, event.ID, repo.ScheduleDelete{ExpectedRevision: event.Revision, RequestKey: "inactive-event-delete"}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrVehicleIneligible)
	_, err = g.DeleteScheduleCondition(sc, item, condition.ID, repo.ScheduleDelete{ExpectedRevision: condition.Revision, RequestKey: "inactive-condition-delete"}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrVehicleIneligible)
}

func seedScheduleVisit(t *testing.T, f garageFixture, sc Context, item uuid.UUID) repo.MeterSummary {
	t.Helper()
	g := f.svc.Garage
	meterID := uuid.New()
	err := f.client.UsageMeter.Create().SetID(meterID).SetEntityID(item).SetName("Engine hours").
		SetDimension(usagemeter.DimensionDuration).SetMode(usagemeter.ModeCounter).SetDisplayUnit("h").Exec(sc)
	require.NoError(t, err)
	err = f.client.MeterSegment.Create().SetMeterID(meterID).SetKind(metersegment.KindInitial).Exec(sc)
	require.NoError(t, err)
	const visitDay = "2026-01-01"
	reading, err := g.RecordReading(sc, testCounterReading(item, meterID, visitDay, "100", "h", "generator-oil"), usageTestNow)
	require.NoError(t, err)
	// Seed the M3 rows directly. Current visit writes use the M6 stock and installation tables.
	entry, err := f.client.MaintenanceEntry.Create().SetEntityID(item).SetName("Engine oil").
		SetDate(types.DateFromString(visitDay).Time()).Save(sc)
	require.NoError(t, err)
	visit, err := f.client.ServiceVisit.Create().SetEntityID(item).SetEntryID(entry.ID).SetGroupID(sc.GID).
		SetPayer(scheduleTestPayer).SetCostKind(scheduleTestCost).SetReadingID(reading.ID).Save(sc)
	require.NoError(t, err)
	def, ok := garage.BuiltinOperation(scheduleOil)
	require.True(t, ok)
	definition, err := json.Marshal(def)
	require.NoError(t, err)
	err = f.client.ServiceLine.Create().SetVisitID(visit.ID).SetLineOrder(0).SetOperationKey(def.Key).
		SetOperationRevision(def.Revision).SetDefinition(string(definition)).SetAnswers("{}").
		SetCategory(def.Category).SetAction(def.Action).SetEffect(def.Effect).Exec(sc)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item, meterID, "2026-12-20", "147.5", "h", "engine-hours"), usageTestNow)
	require.NoError(t, err)
	return repo.MeterSummary{ID: meterID}
}

func verifyScheduleCalculation(t *testing.T, f garageFixture, sc Context, item uuid.UUID, meter repo.MeterSummary) {
	t.Helper()
	g := f.svc.Garage
	for _, basis := range []garage.ServicePlanBasis{garage.ServicePlanManufacturer, garage.ServicePlanPreventive} {
		name := string(basis)
		plan, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
			SchedulePlanSettings: repo.SchedulePlanSettings{Name: name, Basis: basis, Enabled: true}, RequestKey: "plan-" + name,
		}, usageTestNow)
		require.NoError(t, err)
		rule := repo.ScheduleRuleUpdate{ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Oil change", Target: garage.ServiceTarget{Operation: scheduleOil, Effect: "fluid_exchanged"}, OperationRevision: 1,
			Mode: "rolling", Confirmed: true, SourceName: "Fixture owner", Limits: []repo.ScheduleLimitSettings{
				{Variant: "subsequent", Months: 12, MeterID: &meter.ID, Unit: "h", Amount: "50", LeadUsage: "5"},
			},
		}, RequestKey: "rule-" + name}
		preview, err := g.PreviewScheduleRule(sc, item, plan.ID, uuid.Nil, rule, usageTestNow)
		require.NoError(t, err)
		require.NotNil(t, preview.PreviewRuleID)
		var found bool
		for _, previewPlan := range preview.Plans {
			for _, previewRule := range previewPlan.Rules {
				if previewRule.ID == *preview.PreviewRuleID {
					require.Equal(t, plan.ID, previewPlan.ID)
					require.Equal(t, "Oil change", previewRule.Name)
					found = true
				}
			}
		}
		require.True(t, found)
		require.Equal(t, "2.5", preview.Statuses[len(preview.Statuses)-1].Usage.Remaining)
		saved, err := g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, rule, usageTestNow)
		require.NoError(t, err)
		retry, err := g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, rule, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, saved, retry)
	}
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	require.Len(t, snapshot.Statuses, 2)
	require.Equal(t, snapshot.Statuses[0].BaselineID, snapshot.Statuses[1].BaselineID)
	require.Len(t, snapshot.Upcoming, 1)
	require.Len(t, snapshot.Upcoming[0].Reasons, 2)
	key := snapshot.Statuses[1].Occurrence
	_, err = g.ApplyScheduleDecision(sc, item, repo.ScheduleDecisionUpdate{RequestKey: "personal-skip", ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{
		Occurrence: key, Kind: garage.ServiceSkip, Reason: "Use the factory plan this time",
	}}, usageTestNow)
	require.NoError(t, err)
	newStatus, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, snapshot.Statuses[0], newStatus.Statuses[0])
	require.Equal(t, 2, newStatus.Statuses[1].Occurrence.Slot)
	require.Equal(t, "47.5", newStatus.Statuses[1].Usage.Elapsed)
	page, err := g.ServiceUpcoming(sc, uuid.Nil, 20, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Len(t, page.Items[0].Upcoming, 1)
	require.True(t, page.Items[0].Upcoming[0].Actionable)

	usage, err := g.MeterHistory(sc, item, meter.ID, uuid.Nil, 20, usageTestNow)
	require.NoError(t, err)
	reading := usage.Latest
	change := testCounterReading(item, meter.ID, reading.At.Date, "150", "h", "updated-usage")
	change.ReadingID, change.Update.ExpectedRevision, change.Update.Reason = reading.ID, reading.Revision, "Verified meter photograph"
	_, err = g.RecordReading(sc, change, usageTestNow)
	require.NoError(t, err)
	newStatus, err = g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, garage.ScheduleDue, newStatus.Statuses[0].Usage.State)
	require.Equal(t, "0", newStatus.Statuses[0].Usage.Remaining)
}

func createScheduleEventWithCompletion(t *testing.T, f garageFixture, sc Context, item uuid.UUID) uuid.UUID {
	t.Helper()
	g := f.svc.Garage
	track, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Track", Basis: garage.ServicePlanTrack, Enabled: true}, RequestKey: "track-plan",
	}, usageTestNow)
	require.NoError(t, err)
	definition := repo.ScheduleRuleDefinition{Name: "Check before event", Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
		OperationRevision: 1, Mode: "preparation", Confirmed: true, TaskDays: 7}
	prep, err := g.SaveScheduleRule(sc, item, track.ID, uuid.Nil, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: definition, RequestKey: "track-prep"}, usageTestNow)
	require.NoError(t, err)
	context := repo.ScheduleContextSettings{
		Kind: scheduleTestTrack, Name: "Track outing", Date: scheduleEventDay, TimeZone: scheduleTestZone, RepeatMonths: 1, SessionCount: 3, SessionsOpened: 2,
	}
	event, err := g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "track-event", ScheduleContextSettings: context}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "future-occurrence", ScheduleContextSettings: repo.ScheduleContextSettings{
		Kind: scheduleTestTrack, SeriesID: &event.ID, Occurrence: 2,
	}}, usageTestNow)
	require.NoError(t, err)
	visitInput := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "track-visit"}, Title: "Track inspection", Date: scheduleEventDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
	}
	visit, err := g.SaveServiceVisit(sc, item, uuid.Nil, visitInput, false, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleCondition(sc, item, uuid.Nil, repo.ScheduleConditionUpdate{RequestKey: "condition-observed", ScheduleConditionSettings: repo.ScheduleConditionSettings{
		VisitID: &visit.ID, Date: scheduleEventDay, Signal: "service_indicator", Verified: true, AfterService: true,
	}}, usageTestNow)
	require.NoError(t, err)
	status := findScheduleTask(t, g, sc, item, event.ID, garage.ServiceEventPreparation, 0)
	firstLink, err := g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
		Occurrence: status.Occurrence, ServiceLineID: visit.Lines[0].ID, RequestKey: "link-track-work",
	}, usageTestNow)
	require.NoError(t, err)
	definition.Name = "Renamed preparation"
	_, err = g.SaveScheduleRule(sc, item, track.ID, prep.ID, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: definition, RequestKey: "renamed-prep", ExpectedRevision: 1}, usageTestNow)
	require.NoError(t, err)
	status = findScheduleTask(t, g, sc, item, event.ID, garage.ServiceEventPreparation, 0)
	require.Equal(t, garage.ScheduleCompleted, status.State)
	require.Equal(t, firstLink.ID, status.ChecklistLinkID)
	require.Equal(t, visit.Lines[0].ID, status.CompletionID)
	_, err = g.SaveServiceVisit(sc, item, visit.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "track-visit-date-correction", ExpectedRevision: visit.Revision},
		EditFields:     map[string]bool{"date": true}, Date: "2026-12-01",
	}, false, usageTestNow)
	require.NoError(t, err)
	status = findScheduleTask(t, g, sc, item, event.ID, garage.ServiceEventPreparation, 0)
	require.Equal(t, garage.ScheduleDue, status.State)
	require.Equal(t, uuid.Nil, status.CompletionID)
	require.Equal(t, firstLink.ID, status.ChecklistLinkID)
	visitInput.RequestKey = "actual-event-visit"
	actual, err := g.SaveServiceVisit(sc, item, uuid.Nil, visitInput, false, usageTestNow)
	require.NoError(t, err)
	link := repo.ScheduleCompletionUpdate{Occurrence: status.Occurrence, ServiceLineID: actual.Lines[0].ID, RequestKey: "replace-stale-track-link"}
	_, err = g.LinkScheduleCompletion(sc, item, link, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	link.ExpectedLink = &firstLink.ID
	after, err := g.LinkScheduleCompletion(sc, item, link, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, firstLink.ID, after.ID)
	status = findScheduleTask(t, g, sc, item, event.ID, garage.ServiceEventPreparation, 0)
	require.Equal(t, garage.ScheduleCompleted, status.State)
	require.Equal(t, after.ID, status.ChecklistLinkID)
	link.RequestKey = "old-link-token"
	_, err = g.LinkScheduleCompletion(sc, item, link, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	link.RequestKey, link.ExpectedLink = "replace-current-revision-link", &after.ID
	replaced, err := g.LinkScheduleCompletion(sc, item, link, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, after.ID, replaced.ID)
	link.RequestKey = "stale-current-revision-link"
	_, err = g.LinkScheduleCompletion(sc, item, link, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)

	definition.Name, definition.Mode, definition.TaskDays = "Session inspection", "pre_session", 0
	_, err = g.SaveScheduleRule(sc, item, track.ID, uuid.Nil, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: definition, RequestKey: "session-rule"}, usageTestNow)
	require.NoError(t, err)
	status = findScheduleTask(t, g, sc, item, event.ID, garage.ServiceEventPreSession, 2)
	_, err = g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
		Occurrence: status.Occurrence, ServiceLineID: actual.Lines[0].ID, RequestKey: "complete-second-session",
	}, usageTestNow)
	require.NoError(t, err)
	context.SessionCount = 2
	_, err = g.SaveScheduleContext(sc, item, event.ID, repo.ScheduleContextUpdate{
		RequestKey: "remove-unstarted-session", ScheduleContextSettings: context, ExpectedRevision: 1,
	}, usageTestNow)
	require.NoError(t, err)
	context.SessionCount, context.SessionsOpened = 1, 1
	_, err = g.SaveScheduleContext(sc, item, event.ID, repo.ScheduleContextUpdate{
		RequestKey: "remove-completed-session", ScheduleContextSettings: context, ExpectedRevision: 2,
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleSessionHistory)
	return event.ID
}

func findScheduleTask(t *testing.T, g *GarageService, sc Context, item, context uuid.UUID, phase garage.ServiceTaskPhase, session int) garage.ServicePlanProgress {
	t.Helper()
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	for _, status := range snapshot.Statuses {
		if key := status.Occurrence; key.ContextID == context && key.Phase == string(phase) && key.Session == session {
			return status
		}
	}
	t.Fatalf("schedule task missing for %s session %d", phase, session)
	return garage.ServicePlanProgress{}
}

func verifyScheduleArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, oldEvent uuid.UUID) {
	t.Helper()
	destination, err := f.repos.Groups.GroupCreate(sc, "Restore Garage M4", sc.UID)
	require.NoError(t, err)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Independent item", Quantity: 1})
	require.NoError(t, err)
	otherMeter, err := f.svc.Garage.SaveMeter(sc, other.ID, uuid.Nil, repo.MeterUpdate{
		RequestKey: "other-item-meter", MeterSettings: repo.MeterSettings{Name: "Other hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
	}, usageTestNow)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	run := func(gid uuid.UUID, raw []byte) repo.ExportOut {
		t.Helper()
		key := gid.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), raw, nil))
		importJob, err := f.repos.Exports.CreateImport(sc, gid, key, int64(len(raw)), "")
		require.NoError(t, err)
		f.svc.Exports.RunImport(sc, gid, sc.UID, importJob.ID)
		result, err := f.repos.Exports.Get(sc, gid, importJob.ID)
		require.NoError(t, err)
		return result
	}
	invalid := rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
		if name != "schedule_rule_limits.json" {
			return payload
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(payload, &rows))
		require.NotEmpty(t, rows)
		rows[0]["meter_id"] = otherMeter.ID.String()
		updated, err := json.Marshal(rows)
		require.NoError(t, err)
		return updated
	})
	failed := run(destination.ID, invalid)
	require.Equal(t, "failed", failed.Status)
	require.Contains(t, failed.Error, "invalid schedule meter or baseline reading")
	ready, err := f.svc.Exports.IsGroupReadyForImport(sc, destination.ID)
	require.NoError(t, err)
	require.True(t, ready)
	const extraTrackEvents = 21
	overBudget := rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
		if name == "manifest.json" {
			var manifest Manifest
			require.NoError(t, json.Unmarshal(payload, &manifest))
			manifest.Counts["schedule_contexts"] += extraTrackEvents
			updated, err := json.Marshal(manifest)
			require.NoError(t, err)
			return updated
		}
		if name != "schedule_contexts.json" {
			return payload
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(payload, &rows))
		require.NotEmpty(t, rows)
		for range extraTrackEvents {
			row := map[string]any{
				"id": uuid.NewString(), "entity_id": rows[0]["entity_id"], "kind": scheduleTestTrack,
				"name": "Archived track outing", "date": scheduleEventDay, "time_zone": scheduleTestZone,
				"session_count": 100, "occurrence": 1, "revision": 1,
				"created_at": rows[0]["created_at"], "updated_at": rows[0]["updated_at"],
			}
			rows = append(rows, row)
		}
		updated, err := json.Marshal(rows)
		require.NoError(t, err)
		return updated
	})
	failed = run(destination.ID, overBudget)
	require.Equal(t, "failed", failed.Status)
	require.Contains(t, failed.Error, repo.ErrScheduleProjectionLimit.Error())
	failed = run(destination.ID, overBudgetConditionArchive(t, data))
	require.Equal(t, "failed", failed.Status)
	require.Contains(t, failed.Error, repo.ErrScheduleProjectionLimit.Error())
	ready, err = f.svc.Exports.IsGroupReadyForImport(sc, destination.ID)
	require.NoError(t, err)
	require.True(t, ready)
	result := run(destination.ID, data)
	require.Equal(t, "completed", result.Status, result.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(sc)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	got, err := f.svc.Garage.ServiceSchedules(dest, restored.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, got.Plans, 3)
	require.Len(t, got.Contexts, 2)
	require.NotEqual(t, oldEvent, got.Contexts[0].ID)
	require.Equal(t, &got.Contexts[0].ID, got.Contexts[1].SeriesID)
	found := false
	for _, status := range got.Statuses {
		if status.Occurrence.ContextID == got.Contexts[0].ID && status.Occurrence.Phase == string(garage.ServiceEventPreparation) {
			require.Equal(t, garage.ScheduleCompleted, status.State)
			found = true
		}
	}
	require.True(t, found)
	require.Equal(t, 2, got.Contexts[0].SessionCount)
	require.Len(t, got.Conditions, 1)
	require.Equal(t, scheduleEventDay, got.Conditions[0].Date)
	v5, err := f.repos.Groups.GroupCreate(sc, "Restore Garage M3 archive", sc.UID)
	require.NoError(t, err)
	result = run(v5.ID, garageArchiveForVersion(t, data, serviceArchiveVersion))
	require.Equal(t, "completed", result.Status, result.Error)
	legacy, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(v5.ID))).Only(sc)
	require.NoError(t, err)
	dest.GID = v5.ID
	prior, err := f.svc.Garage.ServiceSchedules(dest, legacy.ID, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, prior.Plans)
	visits, err := f.svc.Garage.ServiceHistory(dest, legacy.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, visits.Visits, 3)
}

func TestScheduleRuleLimitValidationBeforeDatabase(t *testing.T) {
	// Use unconfigured services and repositories to verify that invalid input
	// needs neither a storage transaction nor any of the scoped lookups.
	var service GarageService
	var repository repo.GarageRepository
	item, plan := uuid.New(), uuid.New()
	ctx := Context{Context: context.Background()}
	const initial = "initial"
	for _, variants := range [][]string{
		{initial, "subsequent", "severe_initial", "severe_subsequent", initial},
		{initial, initial},
		{"unexpected"},
	} {
		input := repo.ScheduleRuleUpdate{}
		for _, variant := range variants {
			input.Limits = append(input.Limits, repo.ScheduleLimitSettings{Variant: variant})
		}
		for _, rule := range []uuid.UUID{uuid.Nil, uuid.New()} {
			_, err := service.SaveScheduleRule(ctx, item, plan, rule, input, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInterval)
			_, err = service.PreviewScheduleRule(ctx, item, plan, rule, input, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInterval)
			_, err = repository.SaveScheduleRule(ctx, nil, ctx.GID, item, plan, rule, input, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInterval)
			_, err = repository.PreviewScheduleRule(ctx, ctx.GID, item, plan, rule, input, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInterval)
		}
	}
}

const (
	verifiedServiceEvidence = "verified"
	serviceBookEvidence     = "service_book"
)

func TestOEMServiceTargetsKeepIndependentBaselines(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			plan, err := g.SaveSchedulePlan(ctx, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
				SchedulePlanSettings: repo.SchedulePlanSettings{Name: "OEM maintenance", Basis: garage.ServicePlanPreventive, Enabled: true},
				RequestKey:           "oem-plan",
			}, usageTestNow)
			require.NoError(t, err)
			targets := []string{"pdk_gearbox_oil.replace", "pdk_clutch_oil.replace", "transmission_fluid.replace",
				"bmw_inspection_i.inspect", "bmw_inspection_ii.inspect", "factory_intermediate_inspection.inspect",
				"factory_major_inspection.inspect", "accessory_belt.inspect", "accessory_belt.replace", "oxygen_sensor.replace",
				"chassis_mounts_and_bellows.inspect", "cabin_recirculation_filter.replace"}
			const manualDay = "2026-01-01"
			for _, key := range targets {
				def, ok := garage.BuiltinOperation(key)
				require.True(t, ok, key)
				_, err := g.SaveScheduleRule(ctx, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
					ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: def.Label, Target: garage.ServiceTarget{Operation: key, Effect: def.Effect},
						OperationRevision: def.Revision, Mode: "rolling", Confirmed: true,
						Baseline: garage.ServiceDateRange{Earliest: manualDay, Latest: manualDay},
						Limits:   []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Months: 12}}},
					RequestKey: key,
				}, usageTestNow)
				require.NoError(t, err)
			}
			lines := func(keys ...string) []repo.ServiceLineInput {
				out := make([]repo.ServiceLineInput, 0, len(keys))
				for _, key := range keys {
					out = append(out, repo.ServiceLineInput{OperationKey: key, OperationRevision: 1})
				}
				return out
			}
			cost := garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}
			visit := func(day string, keys ...string) repo.ServiceVisit {
				t.Helper()
				v, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, repo.ServiceVisitInput{
					ServiceCommand: repo.ServiceCommand{RequestKey: day}, Date: day, Title: "Visit " + day, ServiceCost: cost, Lines: lines(keys...),
				}, false, usageTestNow)
				require.NoError(t, err)
				return v
			}
			both := visit("2026-02-01", targets[0], targets[1])
			clutch := visit("2026-03-01", targets[1])
			visit("2026-08-01", "vehicle.inspect", "suspension.inspect", "engine_mount.replace", "cabin_air_filter.replace")
			specificMount := visit("2026-06-01", targets[10])
			history, err := g.SaveHistoricalService(ctx, item.ID, uuid.Nil, repo.HistoricalServiceInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "inspection-history"}, Title: "Factory records",
				HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: "2026-05-01", DateTo: "2026-05-01"},
				ServiceCost:    cost, Confidence: verifiedServiceEvidence, Provenance: serviceBookEvidence, Lines: lines(targets[3], targets[5], targets[7]),
			}, usageTestNow)
			require.NoError(t, err)
			snapshot, err := g.ServiceSchedules(ctx, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, snapshot.Statuses, len(targets))
			for _, status := range snapshot.Statuses {
				key := status.Target.Operation
				var recordID uuid.UUID
				var kind, title, day string
				switch key {
				case targets[0]:
					recordID, kind, title, day = both.ID, captureVisitKind, both.Title, both.Date
				case targets[1]:
					recordID, kind, title, day = clutch.ID, captureVisitKind, clutch.Title, clutch.Date
				case targets[3], targets[5], targets[7]:
					recordID, kind, title, day = history.ID, "historical", history.Title, history.DateFrom
				case targets[10]:
					recordID, kind, title, day = specificMount.ID, captureVisitKind, specificMount.Title, specificMount.Date
				default:
					require.Nil(t, status.BaselineSource, key)
					require.Equal(t, manualDay, status.Baseline.Earliest, key)
					continue
				}
				require.NotNil(t, status.BaselineSource, key)
				def, _ := garage.BuiltinOperation(key)
				require.Equal(t, garage.ServiceBaselineSource{RecordID: recordID, Kind: kind, Title: title, Label: def.Label}, *status.BaselineSource, key)
				require.Equal(t, day, status.Baseline.Earliest, key)
			}
			recirculation := visit("2026-07-01", targets[11])
			snapshot, err = g.ServiceSchedules(ctx, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, snapshot.Statuses, len(targets))
			matchedRecirculation := false
			for _, status := range snapshot.Statuses {
				if status.Target.Operation == targets[11] {
					require.NotNil(t, status.BaselineSource)
					require.Equal(t, recirculation.ID, status.BaselineSource.RecordID)
					matchedRecirculation = true
				}
			}
			require.True(t, matchedRecirculation)
		})
	}
}

func TestHistoricalServiceUsageBaselineDatabaseParity(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			checkHistoricalServiceUsageBaseline(t, f)
		})
	}
}

func checkHistoricalServiceUsageBaseline(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	meter := func(name string, mode garage.MeterMode) repo.MeterSummary {
		t.Helper()
		out, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
			RequestKey: name, MeterSettings: repo.MeterSettings{
				Name: name, Mode: mode, Dimension: garage.Duration, DisplayUnit: "h", PriorKnown: mode == garage.Counter,
			},
		}, usageTestNow)
		require.NoError(t, err)
		return out
	}
	hours := meter("Historical engine-hours meter", garage.Counter)
	meter("Historical trip-hours meter", garage.Trips)
	reading := testCounterReading(item.ID, hours.ID, "2026-12-20", "147.5", "h", "historical-engine-hours")
	_, err := g.RecordReading(sc, reading, usageTestNow)
	require.NoError(t, err)
	before, err := g.MeterHistory(sc, item.ID, hours.ID, uuid.Nil, 20, usageTestNow)
	require.NoError(t, err)
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "History-based maintenance", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "history-based-plan",
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "historical-oil-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Oil after historical service", Target: garage.ServiceTarget{Operation: scheduleOil, Effect: "fluid_exchanged"},
			OperationRevision: 1, Mode: string(garage.ServiceRolling), Confirmed: true,
			Limits: []repo.ScheduleLimitSettings{{Variant: catalogRepeat, MeterID: &hours.ID, Unit: "h", Amount: "50"}},
		},
	}, usageTestNow)
	require.NoError(t, err)

	dates := garage.HistoricalDate{Precision: releaseHistoricalPrecision, DateFrom: "2026-09-01", DateTo: "2026-09-30"}
	in := repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "historical-oil-work"}, Title: "Archived engine-oil record",
		HistoricalDate: dates, Provenance: serviceBookEvidence, Confidence: verifiedServiceEvidence,
		ReportedReading: "6000", ReadingUnit: "min",
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}
	var recordID uuid.UUID
	save := func(key string, configure func(*repo.HistoricalServiceInput)) {
		t.Helper()
		in.RequestKey = key
		configure(&in)
		record, err := g.SaveHistoricalService(sc, item.ID, recordID, in, usageTestNow)
		require.NoError(t, err)
		recordID, in.ExpectedRevision = record.ID, record.Revision
	}
	get := func() garage.ServicePlanProgress {
		t.Helper()
		snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		require.Len(t, snapshot.Statuses, 1)
		return snapshot.Statuses[0]
	}
	save("historical-known", func(*repo.HistoricalServiceInput) {})
	status := get()
	require.NotNil(t, status.Usage)
	require.Equal(t, "47.5", status.Usage.Elapsed)
	require.Equal(t, "2.5", status.Usage.Remaining)
	require.Equal(t, &garage.ServiceDateRange{Earliest: dates.DateFrom, Latest: dates.DateTo}, status.Baseline)
	require.NotNil(t, status.BaselineSource)
	require.Equal(t, recordID, status.BaselineSource.RecordID)

	save("historical-mismatch", func(in *repo.HistoricalServiceInput) { in.ReadingUnit = "km" })
	status = get()
	require.True(t, status.Usage == nil || status.Usage.Elapsed == "", "%+v", status.Usage)
	save("historical-unverified", func(in *repo.HistoricalServiceInput) {
		in.ReadingUnit, in.Confidence = "min", captureReportedConfidence
	})
	status = get()
	require.True(t, status.Usage == nil || status.Usage.Elapsed == "", "%+v", status.Usage)
	save("historical-undated", func(in *repo.HistoricalServiceInput) {
		in.Confidence, in.HistoricalDate = verifiedServiceEvidence, garage.HistoricalDate{Precision: "unknown"}
	})
	status = get()
	require.True(t, status.Usage == nil || status.Usage.Elapsed == "", "%+v", status.Usage)
	save("historical-verified-again", func(in *repo.HistoricalServiceInput) { in.HistoricalDate = dates })
	require.Equal(t, "47.5", get().Usage.Elapsed)
	after, err := g.MeterHistory(sc, item.ID, hours.ID, uuid.Nil, 20, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, before, after)

	recordReading := func(day, raw string, change *garage.CounterTransition) {
		t.Helper()
		reading := testCounterReading(item.ID, hours.ID, day, raw, "h", "hours-"+day)
		reading.Update.Transition = change
		_, err := g.RecordReading(sc, reading, usageTestNow)
		require.NoError(t, err)
	}
	recordReading("2026-12-21", "1", &garage.CounterTransition{
		Kind: garage.Replacement, Unit: "h", PriorFinal: "150", NewStart: "0",
	})
	recordReading("2026-12-23", "5", nil)
	save("historical-after-replacement", func(in *repo.HistoricalServiceInput) {
		in.HistoricalDate = garage.HistoricalDate{Precision: "day", DateFrom: "2026-12-22", DateTo: "2026-12-22"}
		in.ReportedReading = "120"
	})
	require.Equal(t, "3", get().Usage.Elapsed)

	const afterRolloverDay = "2026-12-25"
	recordReading("2026-12-24", "1", &garage.CounterTransition{Kind: garage.Rollover, Unit: "h", Capacity: "10"})
	recordReading(afterRolloverDay, "4", nil)
	save("historical-after-rollover", func(in *repo.HistoricalServiceInput) {
		in.HistoricalDate = garage.HistoricalDate{Precision: "day", DateFrom: afterRolloverDay, DateTo: afterRolloverDay}
		in.ReportedReading = "180"
	})
	require.Equal(t, "1", get().Usage.Elapsed)
	save("historical-on-rollover-day", func(in *repo.HistoricalServiceInput) {
		in.HistoricalDate = garage.HistoricalDate{Precision: "day", DateFrom: "2026-12-24", DateTo: "2026-12-24"}
	})
	status = get()
	require.NotNil(t, status.BaselineSource)
	require.Equal(t, recordID, status.BaselineSource.RecordID)
	require.True(t, status.Usage == nil || status.Usage.Elapsed == "", "%+v", status.Usage)

	save("historical-known-second-meter", func(in *repo.HistoricalServiceInput) {
		in.HistoricalDate = garage.HistoricalDate{Precision: "day", DateFrom: afterRolloverDay, DateTo: afterRolloverDay}
	})
	require.Equal(t, "1", get().Usage.Elapsed)
	meter("Unreferenced counter of the same dimension", garage.Counter)
	status = get()
	require.True(t, status.Usage == nil || status.Usage.Elapsed == "", "%+v", status.Usage)
}
