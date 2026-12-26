package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	serviceMigrationID = 20261231000007
	scheduleOil        = "engine_oil.replace"
	scheduleTestPayer  = "current_owner"
	scheduleTestCost   = "unknown"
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
			context := createScheduleEventWithCompletion(t, f, sc, item.ID)
			verifyScheduleArchive(t, f, sc, item, context)
			require.ErrorIs(t, f.repos.Entities.DeleteByGroup(sc, sc.GID, item.ID), repo.ErrGarageDelete)
			preview, err := f.repos.Entities.DeletionPreview(sc, sc.GID, item.ID)
			require.NoError(t, err)
			require.Equal(t, 3, preview.SchedulePlans)
			require.Equal(t, 2, preview.ScheduleContexts)
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
		})
	}
}

func seedScheduleVisit(t *testing.T, f garageFixture, sc Context, item uuid.UUID) repo.MeterSummary {
	t.Helper()
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item, uuid.Nil, repo.MeterUpdate{
		RequestKey: "generator-meter", MeterSettings: repo.MeterSettings{Name: "Engine hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "generator-oil"}, Title: "Engine oil", Date: "2026-01-01",
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Reading: &repo.VisitReading{MeterID: &meter.ID, Observation: &garage.UsageObservation{
			At: garage.UsagePoint{Date: "2026-01-01", Order: 1}, RawValue: "100", Unit: "h",
		}}, Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item, meter.ID, "2026-12-20", "147.5", "h", "engine-hours"), usageTestNow)
	require.NoError(t, err)
	return meter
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
	_, err = g.SaveScheduleRule(sc, item, track.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Check before event", Target: garage.ServiceTarget{Operation: "vehicle.inspect", Effect: "inspection_recorded"},
			OperationRevision: 1, Mode: "preparation", Confirmed: true, TaskDays: 7}, RequestKey: "track-prep",
	}, usageTestNow)
	require.NoError(t, err)
	event, err := g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "track-event", ScheduleContextSettings: repo.ScheduleContextSettings{
		Kind: "track", Name: "Track outing", Date: "2026-12-25", TimeZone: "America/Chicago", RepeatMonths: 1,
	}}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleContext(sc, item, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "future-occurrence", ScheduleContextSettings: repo.ScheduleContextSettings{
		Kind: "track", SeriesID: &event.ID, Occurrence: 2,
	}}, usageTestNow)
	require.NoError(t, err)
	visit, err := g.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "track-visit"}, Title: "Track inspection", Date: "2026-12-25",
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine("vehicle.inspect", nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	for _, status := range snapshot.Statuses {
		if status.Occurrence.ContextID == event.ID {
			_, err := g.LinkScheduleCompletion(sc, item, repo.ScheduleCompletionUpdate{
				Occurrence: status.Occurrence, ServiceLineID: visit.Lines[0].ID, RequestKey: "link-track-work",
			}, usageTestNow)
			require.NoError(t, err)
			return event.ID
		}
	}
	t.Fatal("event preparation status missing")
	return uuid.Nil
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
		if status.Occurrence.ContextID == got.Contexts[0].ID {
			require.Equal(t, garage.ScheduleCompleted, status.State)
			found = true
		}
	}
	require.True(t, found)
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
	require.Len(t, visits.Visits, 2)
}
