package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageTransferScheduleImpact(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("projected schedules", func(t *testing.T) { verifyTransferScheduleImpact(t, f) })
			t.Run("limited schedules", func(t *testing.T) { verifyLimitedTransferScheduleImpact(t, f) })
		})
	}
}

func verifyTransferScheduleImpact(t *testing.T, f garageFixture) {
	t.Helper()
	sc, source := usageFixture(t, f)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: collection.Currency,
		Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)}})
	require.NoError(t, err)
	destination := newGaragePartItem(t, f, sc, "Destination bicycle", 1)
	part := newGaragePartItem(t, f, sc, "Front caliper", 1)
	const (
		day       = "2026-12-25"
		bikeMake  = "Fixture Cycles"
		bikeModel = "Road"
		partMake  = "Fixture Brake"
		partModel = "CAL-1"
	)
	rule := catalog.Rule{Key: "local.transfer-pad", Revision: 1, Operation: "brake_pad.replace", OperationRevision: 1,
		Effect: "component_replaced", Mode: string(garage.ServiceRolling),
		Applies: catalog.Scope{Kind: catalogBicycle, Make: bikeMake, Model: bikeModel, Market: "US", Years: []int{2024},
			Component: &catalog.Component{Make: partMake, Model: partModel, Assembly: "brake_caliper", Positions: []string{testGarageFront}}},
		Limits:  []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: "24", Unit: "day"}}}},
		Sources: []catalog.FactSource{{Publisher: "Fixture Cycle Shop", Document: "Fixture note", Edition: "1", URL: testCatalogSourceURL, Locator: "Item 1"}},
	}
	bundle := catalog.Bundle{Schema: 1, Version: "1", Namespace: "local", Rules: []catalog.Rule{rule}, Identities: []catalog.Identity{}}
	g := New(f.repos, WithScheduleCatalog(loadTestCatalog(t, bundle))).Garage
	assemblies := make(map[uuid.UUID]uuid.UUID)
	bookings := make(map[uuid.UUID]repo.ServiceAppointmentView)
	bookingDay := usageTestNow.Add(time.Hour)
	var installed repo.InstallationView
	for _, host := range []repo.EntityOut{source, destination} {
		key := host.ID.String()
		require.NoError(t, f.client.Entity.UpdateOneID(host.ID).SetManufacturer(bikeMake).SetModelNumber(bikeModel).Exec(repo.FixtureCtx(sc)))
		_, err := g.SaveVehicle(sc, host.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "bike-" + key,
			VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
		require.NoError(t, err)
		assembly, err := g.SaveEquipmentRole(sc, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "assembly-" + key},
			Component: "brake_caliper", Position: testGarageFront, Name: "Front caliper"}, usageTestNow)
		require.NoError(t, err)
		pad, err := g.SaveEquipmentRole(sc, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "pad-" + key},
			Component: testGarageBrakePad, Position: testGarageFront, Name: "Front pads"}, usageTestNow)
		require.NoError(t, err)
		assemblies[host.ID] = assembly.ID
		if host.ID == source.ID {
			fit, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "fit-for-transfer", Changes: []repo.InstallationChangeInput{
				{Kind: garage.FitPart, PartID: part.ID, HostID: &host.ID, RoleID: &assembly.ID, At: garage.UsagePoint{Date: appointmentEarlier, Order: 1}},
			}}, false, usageTestNow)
			require.NoError(t, err)
			installed = fit.Changes[0]
		}
		_, err = g.SaveCatalogObservation(sc, host.ID, assembly.ID, repo.CatalogObservationUpdate{ObservedOn: day,
			Make: partMake, Model: partModel, Confidence: testCatalogObserved, RequestKey: "observe-" + key}, usageTestNow)
		require.NoError(t, err)
		match := repo.CatalogMatchInput{Duty: catalog.Normal}
		matches, err := g.CatalogMatches(sc, host.ID, uuid.Nil, match, usageTestNow)
		require.NoError(t, err)
		adopt := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash,
			NewPlanName: "Brake pads", RequestKey: "adopt-" + key, Selections: []repo.CatalogSelection{{Key: rule.Key,
				ObservationRoleID: &assembly.ID, RoleID: &pad.ID, BaselinePhase: garage.ServicePhaseSubsequent,
				Baseline: garage.ServiceDateRange{Earliest: appointmentEarlier, Latest: appointmentEarlier}}}}
		preview, err := g.PreviewCatalog(sc, host.ID, uuid.Nil, adopt, usageTestNow)
		require.NoError(t, err)
		adopt.PreviewToken = preview.Token
		_, err = g.AdoptCatalog(sc, host.ID, uuid.Nil, adopt, usageTestNow)
		require.NoError(t, err)
		schedule, err := g.ServiceSchedules(sc, host.ID, usageTestNow)
		require.NoError(t, err)
		require.Len(t, schedule.Statuses, 1)
		require.Equal(t, garage.ScheduleDue, schedule.Statuses[0].State)
		bookings[host.ID], err = g.SaveServiceAppointment(sc, host.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
			Name: "Pad replacement", ScheduledDate: day, RequestKey: "book-" + key,
			Targets: []garage.ServiceOccurrenceKey{schedule.Statuses[0].Occurrence},
		}, usageTestNow)
		require.NoError(t, err)
	}
	partTargets := appointmentScheduleFixture(t, f, sc, part.ID, false)
	partBooking, err := g.SaveServiceAppointment(sc, part.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Caliper bench work", ScheduledDate: day, RequestKey: "bench-work", Targets: partTargets,
	}, usageTestNow)
	require.NoError(t, err)
	store := f.repos.Garage.ReminderStore(false)
	beforeRun, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, beforeRun)
	roleID := assemblies[destination.ID]
	transfer := repo.InstallationCommandInput{RequestKey: "move-caliper", Changes: []repo.InstallationChangeInput{
		{Kind: garage.TransferPart, PartID: part.ID, HostID: &destination.ID, RoleID: &roleID, InstallationID: &installed.ID,
			ExpectedRevision: installed.Revision, At: garage.UsagePoint{Date: day, Order: 1}},
	}}
	preview, err := g.ChangeInstallations(sc, transfer, true, bookingDay)
	require.NoError(t, err)
	require.Len(t, preview.ScheduleImpact, 3)
	for _, impact := range preview.ScheduleImpact {
		require.False(t, impact.ProjectionLimited)
		require.Len(t, impact.Appointments, 1)
		booking := impact.Appointments[0]
		require.True(t, booking.WasAvailable)
		if impact.ItemID == part.ID {
			require.Equal(t, partBooking.ID, booking.AppointmentID)
			require.True(t, booking.Available)
			continue
		}
		require.Equal(t, bookings[impact.ItemID].ID, booking.AppointmentID)
		require.False(t, booking.Available)
		require.NotEmpty(t, impact.Deadlines)
		unchanged, err := g.ServiceAppointment(sc, impact.ItemID, booking.AppointmentID, bookingDay)
		require.NoError(t, err)
		require.True(t, unchanged.Targets[0].Available)
	}
	afterPreview, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, afterPreview)
	require.Equal(t, beforeRun.DesiredGeneration, afterPreview.DesiredGeneration)
	_, err = g.ChangeInstallations(sc, transfer, false, bookingDay)
	require.NoError(t, err)
	afterRun, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, afterRun)
	require.Greater(t, afterRun.DesiredGeneration, beforeRun.DesiredGeneration)
	for item, booking := range bookings {
		after, err := g.ServiceAppointment(sc, item, booking.ID, bookingDay)
		require.NoError(t, err)
		require.Equal(t, booking.Targets[0].ID, after.Targets[0].ID)
		require.Equal(t, booking.Targets[0].Occurrence, after.Targets[0].Occurrence)
		require.False(t, after.Targets[0].Available)
	}
	_, err = g.SaveCatalogObservation(sc, destination.ID, roleID, repo.CatalogObservationUpdate{ObservedOn: day,
		Make: partMake, Model: partModel, Confidence: testCatalogObserved, ExpectedRevision: 1, RequestKey: "confirm-destination"}, bookingDay.Add(time.Minute))
	require.NoError(t, err)
	confirmed, err := g.ServiceAppointment(sc, destination.ID, bookings[destination.ID].ID, bookingDay.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, confirmed.Targets[0].Available)

	// An ordinary deletion can't discard this provenance. A collection inventory
	// wipe explicitly removes the related fitments, catalog observations and bookings.
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, source.ID, true), repo.ErrPartsHistory)
	_, err = f.repos.Entities.WipeInventory(sc, sc.GID, false, false, true)
	require.NoError(t, err)
	for _, item := range []uuid.UUID{source.ID, destination.ID, part.ID} {
		_, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, item)
		require.Error(t, err)
	}
}

func verifyLimitedTransferScheduleImpact(t *testing.T, f garageFixture) {
	t.Helper()
	sc, source := usageFixture(t, f)
	g := f.svc.Garage
	destination := newGaragePartItem(t, f, sc, "Destination with a healthy schedule", 1)
	part := newGaragePartItem(t, f, sc, "Transferred speaker", 1)
	supply := newGaragePartItem(t, f, sc, "Inspection supplies before recovery", 2)
	line := serviceLine(appointmentInspect, nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	_, err := g.SaveServiceVisit(sc, source.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "limited-transfer-stock"}, Title: "Inspection before recovery", Date: appointmentDay,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{line},
	}, false, usageTestNow)
	require.NoError(t, err)
	targets := appointmentScheduleFixture(t, f, sc, source.ID, false)
	booking, err := g.SaveServiceAppointment(sc, source.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Booked oil service", ScheduledDate: appointmentDay, RequestKey: "limited-transfer-booking", Targets: targets,
	}, usageTestNow)
	require.NoError(t, err)
	healthyBooking, err := g.SaveServiceAppointment(sc, destination.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Booked destination service", ScheduledDate: appointmentDay, RequestKey: "healthy-transfer-booking",
		Targets: appointmentScheduleFixture(t, f, sc, destination.ID, false),
	}, usageTestNow)
	require.NoError(t, err)
	slot, err := g.SaveEquipmentRole(sc, source.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "limited-transfer-slot"}, Component: "speaker", Name: "Speaker slot",
	}, usageTestNow)
	require.NoError(t, err)
	fitted, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "limited-transfer-fit", Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: part.ID, HostID: &source.ID, RoleID: &slot.ID, At: garage.UsagePoint{Date: appointmentEarlier, Order: 1}},
	}}, false, usageTestNow)
	require.NoError(t, err)
	installed := fitted.Changes[0]

	// Model legacy evidence beyond the per-item cap, including a part without a booking.
	const legacyConditionCount = 501
	for _, item := range []repo.EntityOut{source, part} {
		reports := make([]*ent.ScheduleConditionReportCreate, 0, legacyConditionCount)
		for range legacyConditionCount {
			reports = append(reports, f.client.ScheduleConditionReport.Create().SetEntityID(item.ID).
				SetSignal(budgetConditionSignal).SetDate(appointmentDay))
		}
		require.NoError(t, f.client.ScheduleConditionReport.CreateBulk(reports...).Exec(sc))
	}

	transfer := repo.InstallationCommandInput{RequestKey: "limited-transfer", Changes: []repo.InstallationChangeInput{
		{Kind: garage.TransferPart, PartID: part.ID, HostID: &destination.ID, InstallationID: &installed.ID,
			ExpectedRevision: installed.Revision + 1, At: garage.UsagePoint{Date: appointmentDay, Order: 1}},
	}}
	_, err = g.ChangeInstallations(sc, transfer, true, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	transfer.Changes[0].ExpectedRevision = installed.Revision
	preview, err := g.ChangeInstallations(sc, transfer, true, usageTestNow)
	require.NoError(t, err)
	require.Len(t, preview.Changes, 2)
	require.Len(t, preview.ScheduleImpact, 3)
	var healthyImpact repo.InstallationScheduleImpact
	for _, impact := range preview.ScheduleImpact {
		require.Empty(t, impact.Deadlines)
		switch impact.ItemID {
		case destination.ID:
			healthyImpact = impact
			require.False(t, impact.ProjectionLimited)
			require.Equal(t, []repo.InstallationAppointmentImpact{{AppointmentID: healthyBooking.ID, TargetID: healthyBooking.Targets[0].ID,
				Name: healthyBooking.Name, TargetName: healthyBooking.Targets[0].Name, Date: healthyBooking.ScheduledDate,
				WasAvailable: true, Available: true}}, impact.Appointments)
		case part.ID:
			require.True(t, impact.ProjectionLimited)
			require.Empty(t, impact.Appointments)
		default:
			require.Equal(t, source.ID, impact.ItemID)
			require.True(t, impact.ProjectionLimited)
			require.Equal(t, []repo.InstallationAppointmentImpact{{AppointmentID: booking.ID, TargetID: booking.Targets[0].ID,
				Name: booking.Name, TargetName: booking.Targets[0].Name, Date: booking.ScheduledDate}}, impact.Appointments)
		}
	}
	current, err := g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, current.Installations, 1)
	require.Equal(t, installed.ID, current.Installations[0].ID)
	require.Equal(t, installed.Revision, current.Installations[0].Revision)
	require.Equal(t, source.ID, current.Installations[0].HostID)
	require.Nil(t, current.Installations[0].End)

	for _, item := range []repo.EntityOut{source, part} {
		snapshot, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		require.True(t, snapshot.ProjectionLimited)
		require.NotEmpty(t, snapshot.Conditions)
		report := snapshot.Conditions[0]
		_, err = g.DeleteScheduleCondition(sc, item.ID, report.ID, repo.ScheduleDelete{
			ExpectedRevision: report.Revision, RequestKey: "recover-transfer-preview-" + item.ID.String(),
		}, usageTestNow)
		require.NoError(t, err)
	}
	recovered, err := g.ChangeInstallations(sc, transfer, true, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []repo.InstallationScheduleImpact{healthyImpact}, recovered.ScheduleImpact)
	unchangedBooking, err := g.ServiceAppointment(sc, source.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, booking, unchangedBooking)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)

	restored, copyOfSource := restoreCatalogArchive(t, f, sc, source, ExportSchemaVersion)
	copyOfSupply, err := f.client.Entity.Query().Where(entity.Name(supply.Name), entity.HasGroupWith(group.ID(restored.GID))).Only(restored)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, restored, copyOfSupply.ID, 1)
	restoredBookings, err := g.ServiceAppointments(restored, copyOfSource.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, restoredBookings.Items, 1)
	require.Equal(t, booking.ScheduledDate, restoredBookings.Items[0].ScheduledDate)
	require.Equal(t, booking.Targets[0].Available, restoredBookings.Items[0].Targets[0].Available)
}
