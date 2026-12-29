package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

var garageReleaseVehicles = []struct {
	kind, make, model string
	year              int
	answers           map[string]string
}{
	{catalogAutomobile, "BMW", "M3", 2026, map[string]string{"transmission": "manual"}},
	{"motorcycle", "Honda", "Rebel 500", 2021, map[string]string{"modelCode": "CMX500", "engine": "471 cc"}},
	{catalogBicycle, "Velotric", "Fold 1", 2024, nil},
}

const (
	reminderCaliperReplacement    = "brake_caliper.replace"
	reminderCatalogObservationDay = "2026-12-16"
	reminderCatalogReplacementDay = "2026-12-17"
	reminderCatalogCorrectionDay  = "2026-12-24"
)

func TestGarageFirstReleaseCatalogReminderLoop(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, ordinaryItem := usageFixture(t, f)
			legacy, err := f.repos.MaintEntry.Create(sc, sc.GID, ordinaryItem.ID, repo.MaintenanceEntryCreate{
				Name: "Ordinary service entry", ScheduledDate: types.DateFromString(appointmentDay),
			})
			require.NoError(t, err)
			profiles := make([]repo.VehicleDetail, 0, len(garageReleaseVehicles))
			ids := make([]uuid.UUID, 0, len(garageReleaseVehicles))
			for index := range garageReleaseVehicles {
				item, profile := seedReleaseVehicle(t, f, sc, index)
				ids = append(ids, item.ID)
				profiles = append(profiles, profile)
			}
			addReleaseOwnerPlans(t, f, sc, ids[0])
			store, scope := setupReleaseReminder(t, f, sc, ids[0])
			planned := checkReleaseApplicability(t, f, sc, profiles[0], store, scope)
			booking := bookReleaseVehicle(t, f, sc, ids[0], planned)
			driveReleaseReminders(t, f, sc, booking)
			closed := completeReleaseVehicle(t, f, sc, ids[0], booking)
			ordinary, err := f.repos.MaintEntry.GetScheduled(sc, sc.GID, types.DateFromString(appointmentDay))
			require.NoError(t, err)
			require.Equal(t, []repo.MaintenanceEntry{legacy}, ordinary)
			_, completed, err := f.repos.MaintEntry.Complete(sc, sc.GID, legacy.ID, types.DateFromString(appointmentDay))
			require.NoError(t, err)
			require.True(t, completed)
			verifyReleaseRestore(t, f, sc, closed)
		})
	}
}

func seedReleaseVehicle(t *testing.T, f garageFixture, sc Context, index int) (repo.EntityOut, repo.VehicleDetail) {
	t.Helper()
	model := garageReleaseVehicles[index]
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{
		Name: model.make + " " + model.model, Manufacturer: model.make, ModelNumber: model.model, Quantity: 1,
	})
	require.NoError(t, err)
	g := f.svc.Garage
	in := repo.VehicleUpdate{
		Kind: model.kind, RequestKey: "first-release-profile-" + model.kind,
		VehicleDescription: repo.VehicleDescription{ModelYear: &model.year, Market: "US"},
	}
	switch model.kind {
	case catalogAutomobile:
		in.Trim, in.Powertrain, in.Drivetrain = "base", "gasoline", "RWD"
	case catalogBicycle:
		for _, kind := range g.VehicleDefinitions().Kinds {
			if kind.Key == catalogBicycle {
				capabilities := kind.Defaults
				capabilities.Propulsion = "electric_assist"
				in.Capabilities = &capabilities
			}
		}
	}
	profile, err := g.SaveVehicle(sc, item.ID, in, usageTestNow)
	require.NoError(t, err)
	match := repo.CatalogMatchInput{Duty: catalog.Normal, Answers: model.answers}
	matches, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "matched", matches.State)
	require.Len(t, matches.Matches, 3-index)

	var limits []repo.CatalogLimitChoice
	if model.kind != catalogBicycle {
		meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "first-release-meter-" + model.kind, MeterSettings: repo.MeterSettings{
			Name: testOdometerLabel, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", PriorKnown: true, Primary: true,
		}}, usageTestNow)
		require.NoError(t, err)
		_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, appointmentDay, "1300", "mi", "first-release-reading-"+model.kind), usageTestNow)
		require.NoError(t, err)
		limits = []repo.CatalogLimitChoice{{Variant: catalogRepeat, MeterID: &meter.ID, BaselineLifetime: "0"}}
	}
	selections := make([]repo.CatalogSelection, 0, len(matches.Matches))
	for _, recommendation := range matches.Matches {
		selection := repo.CatalogSelection{
			Key: recommendation.Rule.Key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay},
			Limits: limits,
		}
		if recommendation.Rule.Mode == string(garage.ServiceOnce) {
			selection.BaselinePhase = garage.ServicePhaseInitial
		}
		selections = append(selections, selection)
	}
	adopt := repo.CatalogAdoptionInput{
		CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "Factory maintenance",
		Selections: selections, RequestKey: "first-release-adopt-" + model.kind,
	}
	preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	adopt.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	return item, profile
}

func addReleaseOwnerPlans(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	for _, basis := range []garage.ServicePlanBasis{garage.ServicePlanPreventive, garage.ServicePlanTrack} {
		plan, err := f.svc.Garage.SaveSchedulePlan(sc, item, uuid.Nil, repo.SchedulePlanUpdate{
			RequestKey:           "first-release-plan-" + string(basis),
			SchedulePlanSettings: repo.SchedulePlanSettings{Name: string(basis), Basis: basis, Enabled: true},
		}, usageTestNow)
		require.NoError(t, err)
		_, err = f.svc.Garage.SaveScheduleRule(sc, item, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
			RequestKey: "first-release-rule-" + string(basis),
			ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
				Name: "Owner oil change", Target: garage.ServiceTarget{Operation: scheduleOil, Effect: "fluid_exchanged"},
				Mode: string(garage.ServiceRolling), OperationRevision: 1, Confirmed: true,
				Baseline: garage.ServiceDateRange{Earliest: appointmentEarlier, Latest: appointmentEarlier},
				Limits:   []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Days: 24}},
			},
		}, usageTestNow)
		require.NoError(t, err)
	}
}

func setupReleaseReminder(t *testing.T, f garageFixture, sc Context, item uuid.UUID) (repo.GarageReminderStore, reminders.Scope) {
	t.Helper()
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	dest, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Release fixture", URL: "release-stub", IsActive: true})
	require.NoError(t, err)
	return f.repos.Garage.ReminderStore(false), reminders.Scope{GroupID: sc.GID, ItemID: item, DestinationID: dest.ID}
}

func checkReleaseApplicability(t *testing.T, f garageFixture, sc Context, profile repo.VehicleDetail, store repo.GarageReminderStore, scope reminders.Scope) []garage.ServicePlanProgress {
	t.Helper()
	g := f.svc.Garage
	before, err := g.ServiceSchedules(sc, scope.ItemID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, before.Plans, 3)
	require.Len(t, before.Statuses, 5)
	var factoryOnly reminders.Notice
	for _, candidate := range reminders.Notices(before.Today, before.Statuses, nil) {
		if candidate.Work.Target.Operation == "rear_differential_oil.replace" {
			factoryOnly = candidate
		}
	}
	require.Len(t, factoryOnly.Sources, 1)
	correct := repo.VehicleUpdate{
		Kind: catalogAutomobile, RequestKey: "first-release-correct-year", ExpectedRevision: profile.Profile.Revision,
		VehicleDescription: profile.Profile.VehicleDescription, Capabilities: &profile.Profile.Capabilities,
	}
	correct.ModelYear = new(2025)
	changed, err := g.SaveVehicle(sc, scope.ItemID, correct, usageTestNow)
	require.NoError(t, err)
	review, err := g.ServiceSchedules(sc, scope.ItemID, usageTestNow)
	require.NoError(t, err)
	reviewCount := 0
	for _, status := range review.Statuses {
		if status.ApplicabilityReview {
			reviewCount++
			require.Nil(t, status.Calendar)
			require.Nil(t, status.Usage)
		}
	}
	require.Equal(t, 3, reviewCount)
	stale, err := store.Claim(sc, scope, factoryOnly.Selector, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, stale.Token)
	correct.ExpectedRevision, correct.RequestKey, correct.ModelYear = changed.Profile.Revision, "first-release-confirm-year", new(2026)
	_, err = g.SaveVehicle(sc, scope.ItemID, correct, usageTestNow)
	require.NoError(t, err)
	after, err := g.ServiceSchedules(sc, scope.ItemID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, before.Statuses, after.Statuses)
	return after.Statuses
}

func bookReleaseVehicle(t *testing.T, f garageFixture, sc Context, item uuid.UUID, planned []garage.ServicePlanProgress) repo.ServiceAppointmentView {
	t.Helper()
	keys := make([]garage.ServiceOccurrenceKey, 0, len(planned))
	for _, status := range planned {
		keys = append(keys, status.Occurrence)
	}
	booking, err := f.svc.Garage.SaveServiceAppointment(sc, item, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Combined shop visit", ScheduledDate: appointmentDay, Targets: keys, RequestKey: "first-release-booking",
	}, usageTestNow)
	require.NoError(t, err)
	return booking
}

func driveReleaseReminders(t *testing.T, f garageFixture, sc Context, booking repo.ServiceAppointmentView) {
	t.Helper()
	sent := make(map[string]int)
	send := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		sent[dispatch.ItemName]++
		if dispatch.BookingID == booking.ID {
			require.Len(t, dispatch.Sources, len(booking.Targets)+1)
			require.Contains(t, garageReminderMessage(dispatch), "Combined shop visit")
		}
		return reminders.Accepted
	}
	now := func() time.Time { return usageTestNow }
	require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, now, send, true))
	require.Equal(t, map[string]int{"BMW M3": 1, "Honda Rebel 500": 2, "Velotric Fold 1": 1}, sent)
	require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, now, send, true))
	require.Equal(t, map[string]int{"BMW M3": 1, "Honda Rebel 500": 2, "Velotric Fold 1": 1}, sent)
}

func completeReleaseVehicle(t *testing.T, f garageFixture, sc Context, item uuid.UUID, appointment repo.ServiceAppointmentView) repo.ServiceAppointmentView {
	t.Helper()
	const filter = "engine_oil_filter.replace"
	in := repo.ServiceAppointmentCompletion{
		RequestKey: "first-release-completion", ExpectedRevision: appointment.Revision,
		Visit: repo.ServiceVisitInput{Title: "Combined shop visit", Date: appointmentDay, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
			Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil), serviceLine(filter, nil)}},
	}
	for _, target := range appointment.Targets {
		switch target.Target.Operation {
		case scheduleOil:
			in.Performed = append(in.Performed, repo.AppointmentPerformedWork{TargetID: target.ID, LineIndex: 0})
		case filter:
			in.Performed = append(in.Performed, repo.AppointmentPerformedWork{TargetID: target.ID, LineIndex: 1})
		}
	}
	visit, err := f.svc.Garage.CompleteServiceAppointment(sc, item, appointment.ID, in, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, appointment.EntryID, visit.EntryID)
	require.Len(t, visit.Lines, 2)
	closed, err := f.svc.Garage.ServiceAppointment(sc, item, appointment.ID, usageTestNow)
	require.NoError(t, err)
	deferred := 0
	for _, target := range closed.Targets {
		if target.Outcome == "deferred" {
			deferred++
			require.Equal(t, "rear_differential_oil.replace", target.Target.Operation)
		}
	}
	require.Equal(t, 1, deferred)
	return closed
}

func verifyReleaseRestore(t *testing.T, f garageFixture, sc Context, appointment repo.ServiceAppointmentView) {
	t.Helper()
	data := exportReminderFixture(t, f, sc)
	for _, version := range []int{catalogArchiveVersion, appointmentArchiveVersion} {
		restore := sc
		destination, err := f.repos.Groups.GroupCreate(sc, "Garage release archive", sc.UID)
		require.NoError(t, err)
		restore.GID = destination.ID
		raw := data
		if version != ExportSchemaVersion {
			raw = garageArchiveForVersion(t, data, version)
		}
		result := importReminderFixture(t, f, restore, raw)
		require.Equal(t, "completed", result.Status, result.Error)
		restoreStatus, err := f.svc.Garage.ReminderStatus(restore)
		require.NoError(t, err)
		require.True(t, restoreStatus.Paused && restoreStatus.RestoreReview)
		for index, model := range garageReleaseVehicles {
			item, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(restore.GID)),
				entity.Manufacturer(model.make), entity.ModelNumber(model.model)).Only(restore)
			require.NoError(t, err)
			status, err := f.svc.Garage.ServiceSchedules(restore, item.ID, usageTestNow)
			require.NoError(t, err)
			factory := 0
			for _, plan := range status.Plans {
				for _, rule := range plan.Rules {
					if rule.CatalogSource != nil {
						factory++
					}
				}
			}
			require.Equal(t, 3-index, factory)
			if model.kind != catalogAutomobile {
				continue
			}
			bookings, err := f.svc.Garage.ServiceAppointments(restore, item.ID, uuid.Nil, 10, usageTestNow)
			require.NoError(t, err)
			if version == catalogArchiveVersion {
				require.Empty(t, bookings.Items)
				continue
			}
			require.Len(t, bookings.Items, 1)
			require.Equal(t, appointment.State, bookings.Items[0].State)
			require.NotEqual(t, appointment.EntryID, bookings.Items[0].EntryID)
			require.Len(t, bookings.Items[0].Targets, len(appointment.Targets))
		}
	}
}

func TestGarageCatalogReconfirmationKeepsReminderOccurrence(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g, role, observation := seedCatalogReminderObservation(t, f, sc, item.ID)
			store, scope := setupReleaseReminder(t, f, sc, item.ID)
			check := func(review bool) []reminders.Notice {
				t.Helper()
				out, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
				require.NoError(t, err)
				require.Len(t, out.Statuses, 1)
				status := out.Statuses[0]
				require.Equal(t, review, status.ApplicabilityReview)
				if review {
					require.Nil(t, status.Calendar)
					require.Nil(t, status.Usage)
				} else {
					require.Equal(t, garage.ScheduleOverdue, status.State)
					require.NotNil(t, status.Calendar)
				}
				return reminders.Notices(out.Today, out.Statuses, nil)
			}
			sent := 0
			engine := reminders.Engine{Store: store, Now: func() time.Time { return usageTestNow },
				Send: func(context.Context, reminders.Dispatch) reminders.Result { sent++; return reminders.Accepted }}
			deliver := func(notices []reminders.Notice) {
				t.Helper()
				require.NoError(t, engine.Deliver(sc, sc.GID, item.ID, notices, []uuid.UUID{scope.DestinationID}))
				require.Equal(t, 1, sent)
			}
			original := check(false)
			require.Len(t, original, 1)
			deliver(original)
			bookInput := repo.ServiceAppointmentUpdate{
				Name: "Future pad appointment", ScheduledDate: "2027-01-02", RequestKey: "book-pads-before-replacement",
				Targets: []garage.ServiceOccurrenceKey{original[0].Sources[0].Occurrence},
			}
			booking, err := g.SaveServiceAppointment(sc, item.ID, uuid.Nil, bookInput, usageTestNow)
			require.NoError(t, err)
			first := replaceReminderCaliper(t, g, sc, item.ID, nil, "whole-assembly-replacement")
			second := replaceReminderCaliper(t, g, sc, item.ID, &role, "scoped-caliper-replacement")
			require.Empty(t, check(true))
			deliver(original)
			paused, err := g.ServiceAppointment(sc, item.ID, booking.ID, usageTestNow)
			require.NoError(t, err)
			require.False(t, paused.Targets[0].Available)
			bookInput.RequestKey, bookInput.ExpectedRevision = "reschedule-pads-during-review", booking.Revision
			_, err = g.SaveServiceAppointment(sc, item.ID, booking.ID, bookInput, usageTestNow)
			require.ErrorIs(t, err, repo.ErrServiceRevision)
			fresh, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Fresh stub", URL: "fresh-stub", IsActive: true})
			require.NoError(t, err)
			stale, err := store.Claim(sc, reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: fresh.ID}, original[0].Selector, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, uuid.Nil, stale.Token)
			observation.ExpectedRevision, observation.RequestKey, observation.ObservedOn = 1, "confirm-one-line", reminderCatalogReplacementDay
			observation.AccountedLineIDs = []uuid.UUID{first.Lines[0].ID}
			_, err = g.SaveCatalogObservation(sc, item.ID, role, observation, usageTestNow)
			require.NoError(t, err)
			require.Empty(t, check(true))
			deliver(original)
			stale, err = store.Claim(sc, reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: fresh.ID}, original[0].Selector, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, uuid.Nil, stale.Token)
			observation.ExpectedRevision, observation.RequestKey = 2, "confirm-both-lines"
			observation.AccountedLineIDs = append(observation.AccountedLineIDs, second.Lines[0].ID)
			_, err = g.SaveCatalogObservation(sc, item.ID, role, observation, usageTestNow)
			require.NoError(t, err)
			recovered := check(false)
			require.Equal(t, original, recovered)
			deliver(recovered)
			available, err := g.ServiceAppointment(sc, item.ID, booking.ID, usageTestNow)
			require.NoError(t, err)
			require.True(t, available.Targets[0].Available)
			verifyCatalogReminderCorrection(t, f, g, sc, item, role, first, observation, original[0])
		})
	}
}

func replaceReminderCaliper(t *testing.T, g *GarageService, sc Context, item uuid.UUID, role *uuid.UUID, key string) repo.ServiceVisit {
	t.Helper()
	visit, err := g.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: key}, Title: "Replace caliper",
		Date: reminderCatalogReplacementDay, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines: []repo.ServiceLineInput{{OperationKey: reminderCaliperReplacement, OperationRevision: 1, RoleID: role}},
	}, false, usageTestNow)
	require.NoError(t, err)
	return visit
}

func verifyCatalogReminderCorrection(t *testing.T, f garageFixture, g *GarageService, sc Context, item repo.EntityOut, role uuid.UUID, first repo.ServiceVisit, observation repo.CatalogObservationUpdate, original reminders.Notice) {
	t.Helper()
	decision := garage.ServiceOccurrenceDecision{
		Occurrence: original.Sources[0].Occurrence, Kind: garage.ServiceSnooze,
		Reason: "Review at next inspection", UntilDate: "2027-01-05",
	}
	_, err := g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{RequestKey: "snooze-before-correction", ServiceOccurrenceDecision: decision}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveServiceVisit(sc, item.ID, first.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "correct-confirmed-caliper-date", ExpectedRevision: first.Revision},
		EditFields:     map[string]bool{"date": true},
		Date:           reminderCatalogCorrectionDay,
	}, false, usageTestNow)
	require.NoError(t, err)

	assertReview := func(sc Context, item uuid.UUID) garage.ServicePlanProgress {
		t.Helper()
		snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
		require.NoError(t, err)
		require.Len(t, snapshot.Statuses, 1)
		status := snapshot.Statuses[0]
		require.True(t, status.ApplicabilityReview)
		require.Nil(t, status.Calendar)
		require.Empty(t, reminders.Notices(snapshot.Today, snapshot.Statuses, nil))
		return status
	}
	assertReview(sc, item.ID)
	restored, restoredItem := restoreCatalogArchive(t, f, sc, item, ExportSchemaVersion)
	restoreStatus := assertReview(restored, restoredItem.ID)
	restoredBookings, err := g.ServiceAppointments(restored, restoredItem.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, restoredBookings.Items, 1)
	require.False(t, restoredBookings.Items[0].Targets[0].Available)
	restoredState, err := g.ReminderStatus(restored)
	require.NoError(t, err)
	require.True(t, restoredState.Paused && restoredState.RestoreReview)
	store, restoredScope := setupReleaseReminder(t, f, restored, restoredItem.ID)
	require.NotEqual(t, uuid.Nil, restoreStatus.Occurrence.RevisionID)
	for _, selector := range []reminders.Selector{
		{Work: reminders.ScheduleWork(restoreStatus)},
		{BookingID: restoredBookings.Items[0].ID},
	} {
		claim, err := store.Claim(restored, restoredScope, selector, usageTestNow.AddDate(0, 0, 14))
		require.NoError(t, err)
		require.Equal(t, uuid.Nil, claim.Token)
	}

	observation.ExpectedRevision, observation.RequestKey, observation.ObservedOn = 3, "confirm-corrected-evidence", reminderCatalogCorrectionDay
	observation.AccountedLineIDs = []uuid.UUID{first.Lines[0].ID}
	_, err = g.SaveCatalogObservation(sc, item.ID, role, observation, usageTestNow)
	require.NoError(t, err)
	snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, snapshot.Statuses, 1)
	require.False(t, snapshot.Statuses[0].ApplicabilityReview)
	require.Equal(t, decision.Occurrence, snapshot.Statuses[0].Occurrence)
	require.NotNil(t, snapshot.Statuses[0].Decision)
	require.Equal(t, decision.UntilDate, snapshot.Statuses[0].Decision.UntilDate)
	require.Equal(t, decision.Reason, snapshot.Statuses[0].Decision.Reason)
	require.Empty(t, reminders.Notices(snapshot.Today, snapshot.Statuses, nil))

	decision.Kind, decision.UntilDate, decision.Reason = garage.ServiceSkip, "", "Defer to the next occurrence"
	_, err = g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{RequestKey: "skip-after-reconfirmation", ServiceOccurrenceDecision: decision}, usageTestNow)
	require.NoError(t, err)
	skipped, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, skipped.Statuses, 1)
	require.NotEqual(t, decision.Occurrence, skipped.Statuses[0].Occurrence)
	_, err = g.SaveServiceVisit(sc, item.ID, first.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "correct-after-skip", ExpectedRevision: first.Revision + 1},
		EditFields:     map[string]bool{"date": true},
		Date:           appointmentDay,
	}, false, usageTestNow)
	require.NoError(t, err)
	assertReview(sc, item.ID)
	observation.ExpectedRevision, observation.RequestKey, observation.ObservedOn = 4, "confirm-after-skip", appointmentDay
	_, err = g.SaveCatalogObservation(sc, item.ID, role, observation, usageTestNow)
	require.NoError(t, err)
	afterSkip, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, skipped.Statuses, afterSkip.Statuses)
}

func seedCatalogReminderObservation(t *testing.T, f garageFixture, sc Context, item uuid.UUID) (*GarageService, uuid.UUID, repo.CatalogObservationUpdate) {
	t.Helper()
	const caliper, fixtureMake, fixtureModel, caliperMake, caliperModel = "brake_caliper", "Fixture Cycles", "Road", "Fixture Brake", "CAL-1"
	_, err := f.client.Entity.UpdateOneID(item).SetManufacturer(fixtureMake).SetModelNumber(fixtureModel).Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	operation := catalog.Rule{Key: "local.fixture-pad-reminder", Revision: 1, Operation: "brake_pad.replace", OperationRevision: 1,
		Effect: "component_replaced", Mode: string(garage.ServiceRolling),
		Applies: catalog.Scope{Kind: catalogBicycle, Make: fixtureMake, Model: fixtureModel, Market: "US", Years: []int{2024}, Duty: catalog.Normal,
			Component: &catalog.Component{Make: caliperMake, Model: caliperModel, Assembly: caliper, Positions: []string{testGarageFront}}},
		Limits:  []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: "1", Unit: "month"}}}},
		Sources: []catalog.FactSource{{Publisher: "Fixture Cycle Shop", Document: "Fixture note", Edition: "1", URL: "https://example.test/garage-release", Locator: "Item 1"}},
	}
	local := loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: "1", Namespace: catalog.LocalNamespace, Rules: []catalog.Rule{operation}, Identities: []catalog.Identity{}})
	g := New(f.repos, WithScheduleCatalog(local)).Garage
	_, err = g.SaveVehicle(sc, item, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "reconfirm-bike",
		VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	assembly, err := g.SaveEquipmentRole(sc, item, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "reconfirm-assembly"},
		Component: caliper, Position: testGarageFront, Name: "Front caliper"}, usageTestNow)
	require.NoError(t, err)
	pad, err := g.SaveEquipmentRole(sc, item, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "reconfirm-pad"},
		Component: testGarageBrakePad, Position: testGarageFront, Name: "Front pads"}, usageTestNow)
	require.NoError(t, err)
	observation := repo.CatalogObservationUpdate{ObservedOn: reminderCatalogObservationDay, Make: caliperMake, Model: caliperModel, Confidence: testCatalogObserved, RequestKey: "inspect-caliper"}
	_, err = g.SaveCatalogObservation(sc, item, assembly.ID, observation, usageTestNow)
	require.NoError(t, err)
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	found, err := g.CatalogMatches(sc, item, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	require.Len(t, found.Matches, 1)
	adopt := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: found.CatalogHash, NewPlanName: "Pad maintenance", RequestKey: "adopt-pad-reminder",
		Selections: []repo.CatalogSelection{{Key: operation.Key, ObservationRoleID: &assembly.ID, RoleID: &pad.ID,
			Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay}}},
	}
	preview, err := g.PreviewCatalog(sc, item, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	adopt.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, item, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	return g, assembly.ID, observation
}
