package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	appointmentFluid          = "fluid_exchanged"
	appointmentDay            = "2026-12-25"
	appointmentEarlier        = "2026-12-01"
	appointmentInspect        = "vehicle.inspect"
	appointmentInspection     = "inspection_recorded"
	appointmentPriorMigration = 20261231000009
)

func TestGarageAppointmentPlainUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var item repo.EntityOut
			var legacy repo.MaintenanceEntry
			revisionID := uuid.New()
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), appointmentPriorMigration, func(prior garageFixture) {
				sc, item = usageFixture(t, prior)
				seedAppointmentSchedule(t, prior, sc, item.ID, revisionID)
				var err error
				legacy, err = prior.repos.MaintEntry.Create(sc, sc.GID, item.ID, repo.MaintenanceEntryCreate{
					Name: "Existing ordinary maintenance", ScheduledDate: types.DateFromString(appointmentDay),
				})
				require.NoError(t, err)
			})
			status, err := f.svc.Garage.ServiceSchedules(sc, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, status.Statuses, 1)
			key := status.Statuses[0].Occurrence
			require.Equal(t, revisionID, key.RevisionID)
			require.Equal(t, garage.ScheduleDue, status.Statuses[0].State)
			_, err = f.svc.Garage.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
				Name: "New booking after upgrade", ScheduledDate: appointmentDay,
				RequestKey: "plain-upgrade-appointment", Targets: []garage.ServiceOccurrenceKey{key},
			}, usageTestNow)
			require.NoError(t, err)
			ordinary, err := f.repos.MaintEntry.GetScheduled(sc, sc.GID, types.DateFromString(appointmentDay))
			require.NoError(t, err)
			require.Equal(t, []repo.MaintenanceEntry{legacy}, ordinary)
		})
	}
}

func seedAppointmentSchedule(t *testing.T, f garageFixture, sc Context, itemID, revisionID uuid.UUID) {
	t.Helper()
	// Seed the M4 schedule rows without asking current commands to access M6 history.
	plan, err := f.client.SchedulePlan.Create().SetEntityID(itemID).SetName("Seasonal service").
		SetBasis(string(garage.ServicePlanPreventive)).SetEnabled(true).Save(sc)
	require.NoError(t, err)
	rule, err := f.client.ScheduleRule.Create().SetPlanID(plan.ID).Save(sc)
	require.NoError(t, err)
	err = f.client.ScheduleRuleRevision.Create().SetID(revisionID).SetRuleID(rule.ID).SetRevision(1).
		SetName(scheduleOil).SetOperationKey(scheduleOil).SetOperationRevision(1).SetEffect(appointmentFluid).
		SetMode(string(garage.ServiceRolling)).SetConfirmed(true).SetBaselineFrom(appointmentEarlier).SetBaselineThrough(appointmentEarlier).Exec(sc)
	require.NoError(t, err)
	err = f.client.ScheduleRuleLimit.Create().SetScheduleRevisionID(revisionID).SetVariant("subsequent").SetDays(24).Exec(sc)
	require.NoError(t, err)
}

func TestAppointmentsAndRemindersDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("partial appointment completion", func(t *testing.T) { verifyAppointmentLifecycle(t, f) })
			t.Run("same-day appointment completion", func(t *testing.T) { verifySameDayAppointmentCompletion(t, f) })
			t.Run("delivery retry and tenant isolation", func(t *testing.T) { verifyReminderDispatch(t, f) })
			t.Run("claim lifecycle and interruption", func(t *testing.T) { verifyReminderClaims(t, f) })
			t.Run("reading snooze and skip", func(t *testing.T) { verifyReadingSnooze(t, f) })
			t.Run("limited schedule preserves its booking deadline", func(t *testing.T) { verifyLimitedAppointmentProjection(t, f) })
		})
	}
}

// A cancellation between the log's queries must not turn the booking into a plain task.
func TestMaintenanceLogReadsBookingsInOneSnapshot(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			f.client.Sql().SetMaxOpenConns(4)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			seedAppointmentSchedule(t, f, sc, item.ID, uuid.New())
			schedule, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, schedule.Statuses, 1)
			booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
				Name: "Cancelled while the log is read", ScheduledDate: appointmentDay, RequestKey: "log-snapshot-booking",
				Targets: []garage.ServiceOccurrenceKey{schedule.Statuses[0].Occurrence},
			}, usageTestNow)
			require.NoError(t, err)

			type logReadKey struct{}
			cancelled := false
			f.client.MaintenanceEntry.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
				return ent.QuerierFunc(func(ctx context.Context, query ent.Query) (ent.Value, error) {
					out, err := next.Query(ctx, query)
					if ctx.Value(logReadKey{}) != true || cancelled || err != nil {
						return out, err
					}
					cancelled = true
					_, err = g.CancelServiceAppointment(sc, item.ID, booking.ID,
						repo.ServiceCommand{ExpectedRevision: booking.Revision, RequestKey: "log-snapshot-cancel"}, usageTestNow)
					return out, err
				})
			}))
			log, err := f.repos.MaintEntry.GetMaintenanceByItemID(context.WithValue(sc, logReadKey{}, true), sc.GID, item.ID, repo.MaintenanceFilters{})
			require.NoError(t, err)
			require.True(t, cancelled)
			require.Len(t, log, 1)
			require.Equal(t, &booking.ID, log[0].AppointmentID)

			log, err = f.repos.MaintEntry.GetMaintenanceByItemID(sc, sc.GID, item.ID, repo.MaintenanceFilters{})
			require.NoError(t, err)
			require.Empty(t, log)
		})
	}
}

func verifySameDayAppointmentCompletion(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{Name: "Engine hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
		RequestKey:    "same-day-meter",
	}, usageTestNow)
	require.NoError(t, err)
	recordReading := func(key, clock, value string, order int) uuid.UUID {
		t.Helper()
		change := testCounterReading(item.ID, meter.ID, appointmentDay, value, "h", key)
		change.Update.At.Time, change.Update.At.Order = clock, order
		reading, err := g.RecordReading(sc, change, usageTestNow)
		require.NoError(t, err)
		return reading.ID
	}
	earlier := recordReading("same-day-baseline-reading", "08:00", "100", 1)
	later := recordReading("same-day-completion-reading", "14:00", "120", 2)
	visit := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "same-day-baseline-visit"},
		Title:          "Morning oil change", Date: appointmentDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Reading:     &repo.VisitReading{ReadingID: &earlier},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}
	_, err = g.SaveServiceVisit(sc, item.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Engine service", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "same-day-plan",
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "same-day-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Change oil", Target: garage.ServiceTarget{Operation: scheduleOil, Effect: appointmentFluid}, OperationRevision: 1,
			Mode: "rolling", Confirmed: true,
			Limits: []repo.ScheduleLimitSettings{{Variant: "subsequent", MeterID: &meter.ID, Unit: "h", Amount: "10"}},
		},
	}, usageTestNow)
	require.NoError(t, err)
	snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, snapshot.Statuses, 1)
	require.Equal(t, garage.ScheduleOverdue, snapshot.Statuses[0].State)
	booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Afternoon oil change", ScheduledDate: appointmentDay,
		Targets: []garage.ServiceOccurrenceKey{snapshot.Statuses[0].Occurrence}, RequestKey: "same-day-booking",
	}, usageTestNow)
	require.NoError(t, err)
	visit.Title, visit.Reading = booking.Name, nil
	completion := repo.ServiceAppointmentCompletion{
		Visit: visit, ExpectedRevision: booking.Revision, RequestKey: "same-day-completion",
		Performed: []repo.AppointmentPerformedWork{{TargetID: booking.Targets[0].ID, LineIndex: 0}},
	}
	_, err = g.CompleteServiceAppointment(sc, item.ID, booking.ID, completion, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)

	completion.Visit.Reading = &repo.VisitReading{ReadingID: &later}
	_, err = g.CompleteServiceAppointment(sc, item.ID, booking.ID, completion, false, usageTestNow)
	require.NoError(t, err)
	completed, err := g.ServiceAppointment(sc, item.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "completed", completed.State)
}

func verifyLimitedAppointmentProjection(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	keys := appointmentScheduleFixture(t, f, sc, item.ID, true)
	in := repo.ServiceAppointmentUpdate{
		Name: "Existing booking", ScheduledDate: appointmentDay, Targets: keys[:1], RequestKey: "limited-booking",
	}
	booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	healthy, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Healthy item", Quantity: 1})
	require.NoError(t, err)
	healthyKey := appointmentScheduleFixture(t, f, sc, healthy.ID, false)[0]

	// Earlier versions allowed more than 500 condition reports per item.
	reports := make([]*ent.ScheduleConditionReportCreate, 0, 501)
	for range 501 {
		reports = append(reports, f.client.ScheduleConditionReport.Create().SetEntityID(item.ID).
			SetSignal("legacy_inspection").SetDate(appointmentDay))
	}
	require.NoError(t, f.client.ScheduleConditionReport.CreateBulk(reports...).Exec(sc))
	snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, snapshot.ProjectionLimited)
	require.Empty(t, snapshot.Statuses)
	require.Len(t, snapshot.Conditions, 50)
	view, err := g.ServiceAppointment(sc, item.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "pending", view.State)
	require.False(t, view.Targets[0].Available)

	in.RequestKey, in.ExpectedRevision = "edit-limited-booking", booking.Revision
	_, err = g.SaveServiceAppointment(sc, item.ID, booking.ID, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	completion := repo.ServiceAppointmentCompletion{
		ExpectedRevision: booking.Revision, RequestKey: "complete-limited-booking",
		Visit: repo.ServiceVisitInput{
			Title: in.Name, Date: appointmentDay, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
			Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
		},
	}
	_, err = g.CompleteServiceAppointment(sc, item.ID, booking.ID, completion, true, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	completion.Performed = []repo.AppointmentPerformedWork{{TargetID: booking.Targets[0].ID, LineIndex: 0}}
	_, err = g.CompleteServiceAppointment(sc, item.ID, booking.ID, completion, false, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	entry, err := f.client.MaintenanceEntry.Get(sc, booking.EntryID)
	require.NoError(t, err)
	require.True(t, entry.Date.IsZero())

	registration, err := g.SaveGarageRenewal(sc, item.ID, uuid.Nil, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "limited-registration"},
		GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "registration", Jurisdiction: "TX", EffectiveOn: appointmentEarlier, ExpiresOn: appointmentDay, Remind: true,
		},
	}, usageTestNow)
	require.NoError(t, err)
	coverage, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "limited-coverage"},
		GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "factory", Name: "Independent date coverage", Remind: true,
			WarrantyTerms: garage.WarrantyTerms{StartsOn: appointmentEarlier, ExpiresOn: appointmentDay},
		},
	}, usageTestNow)
	require.NoError(t, err)

	issue, err := g.SaveIssue(sc, item.ID, uuid.Nil, repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "limited-issue"}, Title: "Inspect recurring fault", Severity: "low",
	}, usageTestNow)
	require.NoError(t, err)
	followup, err := g.SaveIssueFollowup(sc, item.ID, issue.ID, uuid.Nil, repo.IssueFollowupInput{
		IssueRequest: repo.IssueRequest{RequestKey: "limited-followup"}, Title: "Recheck the fault", DueDate: appointmentDay,
	}, usageTestNow)
	require.NoError(t, err)

	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	collection, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	_, err = f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Projection limit fixture", URL: "projection-limit-stub", IsActive: true,
	})
	require.NoError(t, err)
	var sent []reminders.Key
	worker := f.svc.BackgroundService
	engine := reminders.Engine{
		Store: f.repos.Garage.ReminderStore(false), Now: func() time.Time { return usageTestNow },
		Send: func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
			for _, source := range dispatch.Sources {
				sent = append(sent, source.Key)
			}
			return reminders.Accepted
		},
	}
	sweep := func(startup bool) {
		t.Helper()
		require.NoError(t, worker.sweepGarageCollection(sc, f.repos.Garage.ReminderStore(false), engine, collection, startup))
	}
	sweep(true)
	want := []reminders.Key{
		{BookingID: booking.ID, Stage: reminders.Due}, {Occurrence: healthyKey, Stage: reminders.Due},
		{RenewalID: registration.ID, Stage: reminders.Approaching}, {CoverageID: coverage.ID, Stage: reminders.Approaching},
		{IssueFollowupID: followup.ID, Stage: reminders.Due},
	}
	require.ElementsMatch(t, want, sent)
	sweep(false)
	require.Len(t, sent, len(want))

	report := snapshot.Conditions[0]
	_, err = g.DeleteScheduleCondition(sc, item.ID, report.ID, repo.ScheduleDelete{
		ExpectedRevision: report.Revision, RequestKey: "recover-limited-booking",
	}, usageTestNow)
	require.NoError(t, err)
	snapshot, err = g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, snapshot.ProjectionLimited)
	sweep(false)
	want = append(want, reminders.Key{Occurrence: keys[0], Stage: reminders.Due}, reminders.Key{Occurrence: keys[1], Stage: reminders.Due})
	require.ElementsMatch(t, want, sent)
	_, err = g.CompleteServiceAppointment(sc, item.ID, booking.ID, completion, false, usageTestNow)
	require.NoError(t, err)
	closed, err := g.ServiceAppointment(sc, item.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "performed", closed.Targets[0].Outcome)
}

func TestGarageReminderDestinationChanges(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			verifyGarageReminderDestinationChanges(t, f)
		})
	}
}

func verifyGarageReminderDestinationChanges(t *testing.T, f garageFixture) {
	t.Helper()
	first, firstItem := usageFixture(t, f)
	second, secondItem := usageFixture(t, f)
	appointmentScheduleFixture(t, f, first, firstItem.ID, false)
	appointmentScheduleFixture(t, f, second, secondItem.ID, false)
	for _, sc := range []Context{first, second} {
		collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
		require.NoError(t, err)
		_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
			Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
		})
		require.NoError(t, err)
	}
	const firstURL, secondURL, disabledURL = "new-garage-stub", "additional-garage-stub", "disabled-garage-stub"
	sent := make(map[string]int)
	now := usageTestNow
	sweep := func(startup bool, wanted map[string]int) {
		t.Helper()
		err := f.svc.BackgroundService.sweepGarageReminders(t.Context(), func() time.Time { return now },
			func(_ context.Context, notice reminders.Dispatch) reminders.Result {
				sent[notice.URL]++
				return reminders.Accepted
			}, startup)
		require.NoError(t, err)
		require.Equal(t, wanted, sent)
	}
	store := f.repos.Garage.ReminderStore(false)
	state := func(sc Context) *ent.GarageReminderRun {
		t.Helper()
		run, err := store.RunState(sc, sc.GID)
		require.NoError(t, err)
		require.NotNil(t, run)
		return run
	}
	sweep(true, map[string]int{})
	old, other := state(first).DesiredGeneration, state(second).DesiredGeneration
	require.Equal(t, old, state(first).EvaluatedGeneration)
	require.Equal(t, other, state(second).EvaluatedGeneration)
	disabled, err := f.repos.Notifiers.Create(second, second.GID, second.UID, repo.NotifierCreate{Name: "Disabled", URL: disabledURL})
	require.NoError(t, err)
	require.Equal(t, other, state(second).DesiredGeneration)
	now = now.Add(time.Minute)

	// A pass can finish with a previously read generation just as the
	// destination is enabled. Neither lock ordering can acknowledge the change.
	var writers sync.WaitGroup
	var recordErr, createErr error
	var installed repo.NotifierOut
	previousCalendar := *state(first).NextCalendarAt
	writers.Go(func() { recordErr = store.RecordRun(first, first.GID, old, now, previousCalendar, false) })
	writers.Go(func() {
		installed, createErr = f.repos.Notifiers.Create(first, first.GID, first.UID, repo.NotifierCreate{
			Name: "First destination", URL: firstURL, IsActive: true,
		})
	})
	writers.Wait()
	require.NoError(t, recordErr)
	require.NoError(t, createErr)
	require.Equal(t, old+1, state(first).DesiredGeneration)
	require.Equal(t, old, state(first).EvaluatedGeneration)
	require.Equal(t, other, state(second).DesiredGeneration)
	wanted := map[string]int{firstURL: 1}
	sweep(false, wanted)
	sweep(false, wanted)

	_, err = f.repos.Notifiers.Update(second, second.UID, installed.ID, repo.NotifierUpdate{Name: installed.Name})
	require.True(t, ent.IsNotFound(err))
	require.Equal(t, old+1, state(first).DesiredGeneration)
	// The account-owned update can originate with a different active tenant.
	_, err = f.repos.Notifiers.Update(second, first.UID, installed.ID, repo.NotifierUpdate{Name: installed.Name})
	require.NoError(t, err)
	require.Equal(t, old+2, state(first).DesiredGeneration)
	require.Equal(t, other, state(second).DesiredGeneration)
	_, err = f.repos.Notifiers.Create(first, first.GID, first.UID, repo.NotifierCreate{Name: "Additional", URL: secondURL, IsActive: true})
	require.NoError(t, err)
	wanted[secondURL] = 1
	sweep(false, wanted)
	_, err = f.repos.Notifiers.Update(second, first.UID, installed.ID, repo.NotifierUpdate{Name: installed.Name, IsActive: true})
	require.NoError(t, err)
	require.Equal(t, old+4, state(first).DesiredGeneration)
	require.Equal(t, other, state(second).DesiredGeneration)
	sweep(false, wanted)

	_, err = f.repos.Notifiers.Update(first, second.UID, disabled.ID, repo.NotifierUpdate{Name: disabled.Name, IsActive: true})
	require.NoError(t, err)
	require.Equal(t, old+4, state(first).DesiredGeneration)
	require.Equal(t, other+1, state(second).DesiredGeneration)
	wanted[disabledURL] = 1
	sweep(false, wanted)
	sweep(false, wanted)

	// A failure during invalidation must also roll the notifier change back.
	injected := errors.New("notifier reminder invalidation unavailable")
	f.client.GarageReminderRun.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, injected })
	})
	_, err = f.repos.Notifiers.Create(first, first.GID, first.UID, repo.NotifierCreate{Name: "Rolled back", URL: "rollback-stub", IsActive: true})
	require.ErrorIs(t, err, injected)
	_, err = f.repos.Notifiers.Update(first, first.UID, installed.ID, repo.NotifierUpdate{Name: installed.Name})
	require.ErrorIs(t, err, injected)
	active, err := f.repos.Notifiers.GetActiveByGroup(first, first.GID)
	require.NoError(t, err)
	require.Len(t, active, 2)
	require.Equal(t, old+4, state(first).DesiredGeneration)
}

func TestGarageNotifierOutcomesOnLoopback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/accepted":
			w.WriteHeader(http.StatusNoContent)
		case "/rejected":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/interrupted":
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		}
	}))
	defer server.Close()
	worker := BackgroundService{notifierConfig: &config.NotifierConf{AllowNets: []string{"127.0.0.1/32"}}}
	for path, want := range map[string]reminders.Result{
		"/accepted": reminders.Accepted, "/rejected": reminders.Rejected, "/interrupted": reminders.Unknown,
	} {
		got := worker.sendGarageReminder(t.Context(), reminders.Dispatch{
			URL: "generic+http://" + strings.TrimPrefix(server.URL, "http://") + path, ItemName: "Garage loopback fixture",
		})
		require.Equal(t, want, got, path)
	}
}

func TestGarageReminderSendHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	finished := make(chan struct{})
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		defer close(finished)
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer server.Close()
	defer close(stop)
	worker := BackgroundService{notifierConfig: &config.NotifierConf{AllowNets: []string{"127.0.0.1/32"}}}
	dispatch := reminders.Dispatch{URL: "generic+" + server.URL, ItemName: "Garage cancellation fixture"}
	result := make(chan reminders.Result, 1)
	go func() { result <- worker.sendGarageReminder(ctx, dispatch) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("notification delivery did not start")
	}
	cancel()
	select {
	case got := <-result:
		require.Equal(t, reminders.Unknown, got)
	case <-time.After(time.Second):
		t.Fatal("notification delivery did not return after cancellation")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("notification HTTP request was not canceled")
	}
	require.Equal(t, reminders.Rejected, worker.sendGarageReminder(ctx, dispatch))
}

func TestGarageFirstEnableUsesServerZone(t *testing.T) {
	t.Setenv("TZ", "America/New_York")
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			verifyGarageZoneSettings(t, f)
		})
	}
}

func verifyGarageZoneSettings(t *testing.T, f garageFixture) {
	t.Helper()
	ctx := t.Context()
	for _, test := range []struct {
		name     string
		explicit *string
		want     string
	}{
		{"default", nil, "America/New_York"},
		{"explicit", new("UTC"), "UTC"},
	} {
		t.Run(test.name, func(t *testing.T) {
			collection, err := f.repos.Groups.GroupCreate(ctx, test.name, uuid.Nil)
			require.NoError(t, err)
			save := func(enabled bool, zone *string) repo.Group {
				t.Helper()
				updated, err := f.repos.Groups.GroupUpdate(ctx, collection.ID, repo.GroupUpdate{
					Name: collection.Name, Currency: collection.Currency,
					Garage: &repo.GarageSettingsUpdate{Enabled: &enabled, TimeZone: zone},
				})
				require.NoError(t, err)
				return updated
			}
			require.Equal(t, test.want, save(true, test.explicit).Garage.TimeZone)
			require.Equal(t, test.want, save(false, nil).Garage.TimeZone)
			require.Equal(t, test.want, save(true, nil).Garage.TimeZone)
			require.Equal(t, "Pacific/Chatham", save(false, new("Pacific/Chatham")).Garage.TimeZone)
			require.Equal(t, "America/New_York", save(true, new(repo.InitialGarageTimeZone())).Garage.TimeZone)
		})
	}
}

func verifyReminderClaims(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	appointmentScheduleFixture(t, f, sc, item.ID, false)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	destination, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Claim fixture", URL: "local-claim-stub", IsActive: true,
	})
	require.NoError(t, err)
	store := f.repos.Garage.ReminderStore(false)
	page, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Len(t, page[0].Notices, 1)
	notice := page[0].Notices[0]
	scope := reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: destination.ID}
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
	claim, err := store.Claim(sc, scope, notice.Selector, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, claim.Token)
	run, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	initialGeneration := run.DesiredGeneration
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, initialGeneration+1, run.DesiredGeneration)
	sale := repo.EntityUpdate{
		ID: item.ID, Name: item.Name, EntityTypeID: item.EntityType.ID,
		Quantity: 1, SoldDate: types.DateFromString(appointmentDay),
	}
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, sale)
	require.NoError(t, err)
	claim, err = store.Claim(sc, scope, notice.Selector, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, claim.Token)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, initialGeneration+1, run.DesiredGeneration)
	sale.SoldDate = types.Date{}
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, sale)
	require.NoError(t, err)
	run, err = store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, initialGeneration+2, run.DesiredGeneration)

	var claims sync.WaitGroup
	tokens := make(chan uuid.UUID, 4)
	for range cap(tokens) {
		claims.Go(func() {
			dispatch, err := store.Claim(sc, scope, notice.Selector, usageTestNow)
			if err != nil {
				t.Errorf("claim: %v", err)
			}
			if dispatch.Token != uuid.Nil {
				tokens <- dispatch.Token
			}
		})
	}
	claims.Wait()
	require.Len(t, tokens, 1)
	var expiryWrites atomic.Int32
	f.client.GarageDelivery.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if mutation.Op().Is(ent.OpUpdate) {
				expiryWrites.Add(1)
			}
			return next.Mutate(ctx, mutation)
		})
	})
	require.NoError(t, store.ExpireInterrupted(sc, scope.GroupID, usageTestNow))
	require.Zero(t, expiryWrites.Load())
	// The process can stop after the provider receives the notice and before
	// it records the acknowledgment. Even a later worker may not assume that
	// the abandoned claim was an unsuccessful send.
	later := usageTestNow.Add(time.Hour)
	require.NoError(t, store.ExpireInterrupted(sc, scope.GroupID, later))
	require.EqualValues(t, 1, expiryWrites.Load())
	require.NoError(t, store.ExpireInterrupted(sc, scope.GroupID, later))
	require.EqualValues(t, 1, expiryWrites.Load())
	claim, err = store.Claim(sc, scope, notice.Selector, later)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, claim.Token)
	status, err := store.Status(sc, scope.GroupID)
	require.NoError(t, err)
	require.Equal(t, 1, status.Uncertain)
}

func verifyReadingSnooze(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	key := appointmentScheduleFixture(t, f, sc, item.ID, false)[0]
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{Name: "Engine hours", Dimension: garage.Duration, DisplayUnit: "h", Mode: garage.Counter, PriorKnown: true},
		RequestKey:    "snooze-meter",
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, appointmentEarlier, "100", "h", "initial-snooze-reading"), usageTestNow)
	require.NoError(t, err)
	store, scope, notice := seedReadingRetry(t, f, sc, item.ID)
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceSnooze},
		RequestKey:                "snooze-by-reading",
		UntilReading:              &repo.ScheduleSnoozeReading{MeterID: meter.ID, Unit: "h", Quantity: "125"},
	}, usageTestNow)
	require.NoError(t, err)
	before, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, garage.ScheduleDue, before.Statuses[0].State)
	require.NotNil(t, before.Statuses[0].Decision)
	require.Empty(t, reminders.Notices(before.Today, before.Statuses, nil))
	require.NotNil(t, before.Statuses[0].Decision.UntilUsage)
	decimalSnooze := *before.Statuses[0].Decision.UntilUsage
	decimalSnooze.Quantity = "120.5"
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{
			Occurrence: key, Kind: garage.ServiceSnooze, UntilUsage: &decimalSnooze,
		},
		RequestKey: "snooze-by-decimal-total",
	}, usageTestNow)
	require.NoError(t, err)
	destination, err := f.repos.Groups.GroupCreate(sc, "Restore snooze", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	finished := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", finished.Status, finished.Error)
	restoredItem, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(sc)
	require.NoError(t, err)
	restoredSchedule, err := g.ServiceSchedules(dest, restoredItem.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, restoredSchedule.Statuses, 1)
	require.NotNil(t, restoredSchedule.Statuses[0].Decision)
	require.NotNil(t, restoredSchedule.Statuses[0].Decision.UntilUsage)
	require.Equal(t, decimalSnooze.Quantity, restoredSchedule.Statuses[0].Decision.UntilUsage.Quantity)
	later := usageTestNow.Add(time.Minute)
	_, _, err = store.RetryItems(sc, sc.GID, uuid.Nil, later)
	require.NoError(t, err)
	retry, err := f.client.GarageDelivery.Query().Where(garagedelivery.DestinationID(scope.DestinationID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, garagedelivery.StateDormant, retry.State)
	_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, appointmentDay, "125", "h", "later-snooze-reading"), usageTestNow)
	require.NoError(t, err)
	after, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, after.Statuses[0].Decision)
	require.Len(t, reminders.Notices(after.Today, after.Statuses, nil), 1)
	resumed, err := store.Claim(sc, scope, notice.Selector, later)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, resumed.Token)
	require.NoError(t, store.Resolve(sc, scope, resumed, reminders.Accepted, later))
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceSkip, Reason: "Intentional deferral"},
		RequestKey:                "skip-after-snooze",
	}, usageTestNow)
	require.NoError(t, err)
	skipped, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, key.Slot+1, skipped.Statuses[0].Occurrence.Slot)
	require.Equal(t, before.Statuses[0].BaselineID, skipped.Statuses[0].BaselineID)
}

func seedReadingRetry(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID) (repo.GarageReminderStore, reminders.Scope, reminders.Notice) {
	t.Helper()
	g, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	destination, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Snooze fixture", URL: "local-snooze-stub", IsActive: true,
	})
	require.NoError(t, err)
	store := f.repos.Garage.ReminderStore(false)
	page, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Len(t, page[0].Notices, 1)
	notice := page[0].Notices[0]
	scope := reminders.Scope{GroupID: sc.GID, ItemID: itemID, DestinationID: destination.ID}
	dispatch, err := store.Claim(sc, scope, notice.Selector, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, dispatch.Token)
	require.NoError(t, store.Resolve(sc, scope, dispatch, reminders.Rejected, usageTestNow))
	return store, scope, notice
}

func appointmentScheduleFixture(t *testing.T, f garageFixture, sc Context, item uuid.UUID, includeInspection bool) []garage.ServiceOccurrenceKey {
	t.Helper()
	g := f.svc.Garage
	plan, err := g.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Seasonal service", Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "reminder-plan-" + item.String(),
	}, usageTestNow)
	require.NoError(t, err)
	targets := []garage.ServiceTarget{{Operation: scheduleOil, Effect: appointmentFluid}}
	if includeInspection {
		targets = append(targets, garage.ServiceTarget{Operation: appointmentInspect, Effect: appointmentInspection})
	}
	for _, target := range targets {
		_, err := g.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
			RequestKey: "reminder-rule-" + target.Operation + "-" + item.String(),
			ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
				Name: target.Operation, Target: target, OperationRevision: 1, Mode: string(garage.ServiceRolling), Confirmed: true,
				Baseline: garage.ServiceDateRange{Earliest: appointmentEarlier, Latest: appointmentEarlier},
				Limits:   []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Days: 24}},
			},
		}, usageTestNow)
		require.NoError(t, err)
	}
	snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
	require.NoError(t, err)
	byOperation := make(map[string]garage.ServiceOccurrenceKey)
	for _, status := range snapshot.Statuses {
		require.Equal(t, garage.ScheduleDue, status.State)
		byOperation[status.Target.Operation] = status.Occurrence
	}
	keys := make([]garage.ServiceOccurrenceKey, 0, len(targets))
	for _, target := range targets {
		require.NotEqual(t, uuid.Nil, byOperation[target.Operation].RevisionID)
		keys = append(keys, byOperation[target.Operation])
	}
	return keys
}

func verifyAppointmentLifecycle(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	outsider, _ := usageFixture(t, f)
	keys := appointmentScheduleFixture(t, f, sc, item.ID, true)
	g := f.svc.Garage
	in := repo.ServiceAppointmentUpdate{Name: "Workshop visit", ScheduledDate: appointmentDay, Targets: keys, RequestKey: "book-work"}
	appointment, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Len(t, appointment.Targets, 2)
	replayed, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, appointment, replayed)

	_, err = g.ServiceAppointment(outsider, item.ID, appointment.ID, usageTestNow)
	require.True(t, ent.IsNotFound(err), "other-collection lookup returned %v", err)
	_, err = g.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: in.Name, ScheduledDate: appointmentDay, Targets: keys, RequestKey: "duplicate-booking",
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)

	date := types.DateFromString(appointmentDay)
	ordinary, err := f.repos.MaintEntry.Create(sc, sc.GID, item.ID, repo.MaintenanceEntryCreate{Name: "Ordinary", ScheduledDate: date})
	require.NoError(t, err)
	legacy, err := f.repos.MaintEntry.GetScheduled(sc, sc.GID, date)
	require.NoError(t, err)
	require.Equal(t, []repo.MaintenanceEntry{ordinary}, legacy)
	_, changed, err := f.repos.MaintEntry.Complete(sc, sc.GID, appointment.EntryID, date)
	require.ErrorIs(t, err, repo.ErrBookedMaintenance)
	_, patchErr := f.repos.MaintEntry.Patch(sc, sc.GID, appointment.EntryID, repo.MaintenanceEntryPatch{Cost: new(0.0)})
	require.ErrorIs(t, patchErr, repo.ErrBookedMaintenance)
	require.False(t, changed)
	_, changed, err = f.repos.MaintEntry.Complete(sc, sc.GID, ordinary.ID, date)
	require.NoError(t, err)
	require.True(t, changed)

	in.RequestKey, in.ExpectedRevision, in.ScheduledDate = "move-booking", appointment.Revision, usageTestNow.Format(time.DateOnly)
	moved, err := g.SaveServiceAppointment(sc, item.ID, appointment.ID, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, appointment.EntryID, moved.EntryID)
	require.Equal(t, appointment.Targets, moved.Targets)
	partial := repo.ServiceAppointmentCompletion{
		ExpectedRevision: moved.Revision, RequestKey: "finish-booking",
		Performed: []repo.AppointmentPerformedWork{{TargetID: moved.Targets[0].ID, LineIndex: 0}},
		Visit: repo.ServiceVisitInput{
			Title: in.Name, Date: appointmentDay, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
			Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
		},
	}
	supply := newGaragePartItem(t, f, sc, "Booked service consumables", 2)
	partial.Visit.Lines[0].Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	partial.Visit.Lines[0].PartActions = []repo.ServicePartAction{{Kind: garage.FitPart, Order: 1,
		NewPart: &repo.NewServicePart{Name: "Component fitted at booking"}}}
	checkEffectsRolledBack := func() {
		t.Helper()
		checkGarageStockBalance(t, f, sc, supply.ID, 2)
		created, err := f.client.Entity.Query().Where(entity.Name("Component fitted at booking"), entity.HasGroupWith(group.ID(sc.GID))).Exist(sc)
		require.NoError(t, err)
		require.False(t, created)
	}
	injected := errors.New("booked installation write unavailable")
	armed := true
	f.client.GarageInstallationRevision.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			if armed && mutation.Op().Is(ent.OpCreate) {
				return nil, injected
			}
			return next.Mutate(ctx, mutation)
		})
	})
	_, err = g.CompleteServiceAppointment(sc, item.ID, moved.ID, partial, false, usageTestNow)
	armed = false
	require.ErrorIs(t, err, injected)
	entry, err := f.client.MaintenanceEntry.Query().Where(maintenanceentry.ID(moved.EntryID)).Only(sc)
	require.NoError(t, err)
	require.True(t, entry.Date.IsZero(), "the rejected conversion left a completion date")
	checkEffectsRolledBack()

	preview, err := g.CompleteServiceAppointment(sc, item.ID, moved.ID, partial, true, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, appointment.EntryID, preview.EntryID)
	unchanged, err := g.ServiceAppointment(sc, item.ID, moved.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, moved, unchanged)
	checkEffectsRolledBack()
	visit, err := g.CompleteServiceAppointment(sc, item.ID, moved.ID, partial, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, appointment.EntryID, visit.EntryID)
	require.Len(t, visit.Lines, 1)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
	part, err := f.client.Entity.Query().Where(entity.Name("Component fitted at booking"), entity.HasGroupWith(group.ID(sc.GID))).Only(sc)
	require.NoError(t, err)
	mounts, err := g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, mounts.Installations, 1)
	require.Equal(t, visit.Lines[0].ID, *mounts.Installations[0].FitLineID)
	replayedVisit, err := g.CompleteServiceAppointment(sc, item.ID, moved.ID, partial, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, visit, replayedVisit)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
	closed, err := g.ServiceAppointment(sc, item.ID, moved.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "completed", closed.State)
	require.Equal(t, "performed", closed.Targets[0].Outcome)
	require.Equal(t, &visit.Lines[0].ID, closed.Targets[0].PerformedLine)
	require.Equal(t, "deferred", closed.Targets[1].Outcome)

	snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	for _, status := range snapshot.Statuses {
		if status.Target.Operation == appointmentInspect {
			require.Equal(t, keys[1], status.Occurrence)
			require.Equal(t, garage.ScheduleDue, status.State)
		} else {
			require.NotEqual(t, keys[0], status.Occurrence)
		}
	}
	verifyAppointmentArchive(t, f, sc, item, closed)
}

func verifyAppointmentArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, closed repo.ServiceAppointmentView) {
	t.Helper()
	_, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Excluded notifier", URL: "archive-secret-stub"})
	require.NoError(t, err)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Spare generator", Quantity: 1})
	require.NoError(t, err)
	otherTarget := appointmentScheduleFixture(t, f, sc, other.ID, false)[0]
	data := exportReminderFixture(t, f, sc)
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	manifest, err := readManifest(archive, newImportReadBudget(maxImportManifestBytes))
	require.NoError(t, err)
	require.Equal(t, ExportSchemaVersion, manifest.SchemaVersion)
	for _, file := range archive.File {
		require.NotContains(t, []string{"garage_deadlines.json", "garage_deliveries.json", "garage_reminder_runs.json"}, file.Name)
		if file.Name == "notifiers.json" {
			reader, err := file.Open()
			require.NoError(t, err)
			var rows []map[string]any
			require.NoError(t, json.NewDecoder(reader).Decode(&rows))
			require.NoError(t, reader.Close())
			require.Empty(t, rows)
		}
	}
	destination, err := f.repos.Groups.GroupCreate(sc, "Restore appointments", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	store := f.repos.Garage.ReminderStore(false)
	require.NoError(t, store.RecordRun(dest, dest.GID, 0, usageTestNow, usageTestNow.Add(time.Hour), false))
	invalid := rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
		if name != "service_appointment_targets.json" {
			return payload
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(payload, &rows))
		require.Len(t, rows, 2)
		rows[0]["schedule_revision_id"] = otherTarget.RevisionID.String()
		updated, err := json.Marshal(rows)
		require.NoError(t, err)
		return updated
	})
	failed := importReminderFixture(t, f, dest, invalid)
	require.Equal(t, "failed", failed.Status)
	require.Contains(t, failed.Error, "invalid appointment target references")
	ready, err := f.svc.Exports.IsGroupReadyForImport(sc, dest.GID)
	require.NoError(t, err)
	require.True(t, ready)
	finished := importReminderFixture(t, f, dest, data)
	require.Equal(t, "completed", finished.Status, finished.Error)
	run, err := store.RunState(dest, dest.GID)
	require.NoError(t, err)
	require.NotNil(t, run)
	require.Nil(t, run.NextCalendarAt)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(sc)
	require.NoError(t, err)
	page, err := f.svc.Garage.ServiceAppointments(dest, restored.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	copy := page.Items[0]
	require.NotEqual(t, closed.ID, copy.ID)
	require.NotEqual(t, closed.EntryID, copy.EntryID)
	require.NotEqual(t, *closed.VisitID, *copy.VisitID)
	require.Equal(t, closed.Targets[1].Outcome, copy.Targets[1].Outcome)
	require.NotEqual(t, closed.Targets[0].PerformedLine, copy.Targets[0].PerformedLine)
	part, err := f.client.Entity.Query().Where(entity.Name("Component fitted at booking"), entity.HasGroupWith(group.ID(dest.GID))).Only(sc)
	require.NoError(t, err)
	mounts, err := f.svc.Garage.Installations(dest, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, mounts.Installations, 1)
	require.Equal(t, copy.Targets[0].PerformedLine, mounts.Installations[0].FitLineID)
	verifyLegacyAppointmentArchive(t, f, sc, item, data)

	status, err := f.svc.Garage.ReminderStatus(dest)
	require.NoError(t, err)
	require.True(t, status.Paused && status.RestoreReview)
	_, err = f.repos.Notifiers.Create(dest, dest.GID, dest.UID, repo.NotifierCreate{
		Name: "Stub after restore", URL: "stub-after-restore", IsActive: true,
	})
	require.NoError(t, err)
	checkQuiet := func(collection repo.Group) {
		t.Helper()
		store := f.repos.Garage.ReminderStore(false)
		now := func() time.Time { return usageTestNow.Add(48 * time.Hour) }
		engine := reminders.Engine{Store: store, Now: now, Send: func(context.Context, reminders.Dispatch) reminders.Result {
			t.Error("restored reminder was replayed")
			return reminders.Unknown
		}}
		require.NoError(t, f.svc.BackgroundService.sweepGarageCollection(dest, store, engine, collection, true))
	}
	collection, err := f.repos.Groups.GroupByID(dest, dest.GID)
	require.NoError(t, err)
	require.True(t, collection.Garage.RemindersPaused)
	resumed, err := f.repos.Groups.GroupUpdate(dest, dest.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	checkQuiet(resumed)
	status, err = f.svc.Garage.ReminderStatus(dest)
	require.NoError(t, err)
	require.False(t, status.Paused || status.RestoreReview)
	require.NotNil(t, status.LastEvaluatedAt)
}

func verifyLegacyAppointmentArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, current []byte) {
	t.Helper()
	legacy := garageArchiveForVersion(t, current, appointmentArchiveVersion)
	destination, err := f.repos.Groups.GroupCreate(sc, "Restore version 8 appointments", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	finished := importReminderFixture(t, f, dest, legacy)
	require.Equal(t, "completed", finished.Status, finished.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(sc)
	require.NoError(t, err)
	page, err := f.svc.Garage.ServiceAppointments(dest, restored.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
}

func exportReminderFixture(t *testing.T, f garageFixture, sc Context) []byte {
	t.Helper()
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	return data
}

func importReminderFixture(t *testing.T, f garageFixture, dest Context, data []byte) repo.ExportOut {
	t.Helper()
	bucket, err := blob.OpenBucket(dest, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	key := dest.GID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(dest, f.repos.Attachments.GetFullPath(key), data, nil))
	job, err := f.repos.Exports.CreateImport(dest, dest.GID, key, int64(len(data)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(dest, dest.GID, dest.UID, job.ID)
	result, err := f.repos.Exports.Get(dest, dest.GID, job.ID)
	require.NoError(t, err)
	return result
}

func verifyReminderDispatch(t *testing.T, f garageFixture) {
	t.Helper()
	first, itemA := usageFixture(t, f)
	second, itemB := usageFixture(t, f)
	appointmentScheduleFixture(t, f, first, itemA.ID, false)
	appointmentScheduleFixture(t, f, second, itemB.ID, false)
	for _, sc := range []Context{first, second} {
		g, err := f.repos.Groups.GroupByID(sc, sc.GID)
		require.NoError(t, err)
		_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
			Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
		})
		require.NoError(t, err)
	}
	const bad, good, other = "local-stub-failure", "local-stub-success", "local-stub-other-collection"
	for _, dest := range []struct {
		ctx Context
		url string
	}{{first, bad}, {first, good}, {second, other}} {
		_, err := f.repos.Notifiers.Create(dest.ctx, dest.ctx.GID, dest.ctx.UID, repo.NotifierCreate{Name: dest.url, URL: dest.url, IsActive: true})
		require.NoError(t, err)
	}
	now := usageTestNow.Add(48 * time.Hour)
	attempts := make(map[string]int)
	send := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		attempts[dispatch.URL]++
		require.Len(t, dispatch.Sources, 1)
		require.Equal(t, appointmentDay, dispatch.Sources[0].Day)
		require.Equal(t, reminders.Due, dispatch.Sources[0].Stage)
		if dispatch.URL == bad && attempts[bad] == 1 {
			return reminders.Rejected
		}
		return reminders.Accepted
	}
	worker := f.svc.BackgroundService
	sweep := func(startup bool) error {
		return worker.sweepGarageReminders(t.Context(), func() time.Time { return now }, send, startup)
	}
	require.ErrorContains(t, sweep(true), "notification failed and will retry")
	require.Equal(t, map[string]int{bad: 1, good: 1, other: 1}, attempts)
	require.NoError(t, sweep(true))
	now = now.Add(time.Minute)
	require.NoError(t, sweep(false))
	require.NoError(t, sweep(true))
	require.Equal(t, map[string]int{bad: 2, good: 1, other: 1}, attempts)
	count, err := f.client.GarageDelivery.Query().Where(garagedelivery.StateEQ(garagedelivery.StateDelivered)).Count(t.Context())
	require.NoError(t, err)
	require.Equal(t, 3, count)
}

func TestCancelledAppointmentDoesNotCountAsPendingMaintenance(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			keys := appointmentScheduleFixture(t, f, sc, item.ID, false)
			booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
				Name: "Cancellation count fixture", ScheduledDate: appointmentDay, Targets: keys,
				RequestKey: "pending-count-booking",
			}, usageTestNow)
			require.NoError(t, err)
			check := func(want int) {
				t.Helper()
				checklist, err := g.GarageSaleChecklist(sc, item.ID, usageTestNow)
				require.NoError(t, err)
				require.Equal(t, want, checklist.PendingMaintenance)
				vehicle, err := g.Vehicle(sc, item.ID, false, true)
				require.NoError(t, err)
				require.Equal(t, want, vehicle.PendingMaintenance)
			}
			check(1)
			_, err = g.CancelServiceAppointment(sc, item.ID, booking.ID, repo.ServiceCommand{
				RequestKey: "pending-count-cancel", ExpectedRevision: booking.Revision,
			}, usageTestNow)
			require.NoError(t, err)
			check(0)
		})
	}
}

func TestReviewAppointmentRestore(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Review", Basis: garage.ServicePlanPreventive, Enabled: true}, RequestKey: uuid.NewString()}, usageTestNow)
			require.NoError(t, err)
			for _, rule := range []repo.ScheduleRuleDefinition{
				{Name: "Inspection", Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect}, OperationRevision: 1, Mode: wheelConditionTestMode, ConditionSignal: "condition_review_indicator", ConditionCompare: garage.ServiceConditionIndicator, Confirmed: true},
				{Name: scheduleOil, Target: garage.ServiceTarget{Operation: scheduleOil, Effect: appointmentFluid}, OperationRevision: 1, Mode: string(garage.ServiceRolling), Confirmed: true, Limits: []repo.ScheduleLimitSettings{{Variant: "initial", Days: 10}, {Variant: catalogRepeat, Days: 24}}},
			} {
				_, err = g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{ScheduleRuleDefinition: rule, RequestKey: uuid.NewString()}, usageTestNow)
				require.NoError(t, err)
			}
			snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, snapshot.Statuses, 2)
			phases := []string{}
			for _, s := range snapshot.Statuses {
				phases = append(phases, s.Occurrence.Phase)
				in := repo.ServiceAppointmentUpdate{Name: "Review booking", ScheduledDate: appointmentDay, RequestKey: uuid.NewString(), Targets: []garage.ServiceOccurrenceKey{s.Occurrence}}
				booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.NoError(t, err)
				require.True(t, booking.Targets[0].Available)
				in.RequestKey = uuid.NewString()
				_, err = g.SaveServiceAppointment(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.Error(t, err)
			}
			require.ElementsMatch(t, []string{"", "interval_review"}, phases)
			// Exercise the restore predicate independently of which interval modes
			// currently project a review occurrence.
			for _, mode := range []string{string(garage.ServiceFixed), string(garage.ServiceOnce), wheelConditionTestMode} {
				tx, err := f.svc.Exports.db.Sql().BeginTx(sc, nil)
				require.NoError(t, err)
				query := rebindPlaceholders("UPDATE schedule_rule_revisions SET mode=? WHERE mode='rolling'", driver)
				_, err = tx.ExecContext(sc, query, mode)
				require.NoError(t, err)
				err = repo.ValidateRestoredAppointments(sc, tx, driver, sc.GID)
				require.NoError(t, tx.Rollback())
				if mode == wheelConditionTestMode {
					require.ErrorContains(t, err, "invalid appointment target references")
				} else {
					require.NoError(t, err)
				}
			}
			dst, err := f.repos.Groups.GroupCreate(sc, "Review restore", sc.UID)
			require.NoError(t, err)
			dest := sc
			dest.GID = dst.ID
			result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
			require.Equal(t, "completed", result.Status, result.Error)
		})
	}
}
