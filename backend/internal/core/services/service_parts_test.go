package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	garageM5MigrationID     = 20261231000010
	testLegacyDateYear      = 42
	testServiceCurrentOwner = "current_owner"
	testServiceUnknown      = "unknown"
	testServiceReported     = "reported"
)

func TestGaragePartsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), serviceMigrationID)
			sc, host := usageFixture(t, f)
			part := newGaragePartItem(t, f, sc, "Replacement amplifier", 1)
			supply := newGaragePartItem(t, f, sc, "Wiring supplies", 4)
			checkPartsStockService(t, f, sc, host, supply)
			checkPartsInstallations(t, f, sc, host, part)
			checkSupplyHistoryExclusivity(t, f, sc, host)
			checkHistoricalComponentBounds(t, f, sc, host, part)
			checkSupersededInstallationRestore(t, f, sc)
			checkPartsRoundTrip(t, f, sc, host, supply)
			checkInstallDuringService(t, f, sc, host, supply)
			checkRoleAndSaleReview(t, f, sc)
			checkSupplyHistoryRace(t, f, sc, host)
			checkStockDateCorrections(t, f, sc, host)
			checkReconcileStockDate(t, f, sc, host)
			checkMountedUsageThroughToday(t, f)
		})
	}
}

func TestGaragePartsPlainUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var host repo.EntityOut
			var appointmentID, entryID uuid.UUID
			revisionID := uuid.New()
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), garageM5MigrationID, func(prior garageFixture) {
				sc, host = usageFixture(t, prior)
				seedAppointmentSchedule(t, prior, sc, host.ID, revisionID)
				entry, err := prior.client.MaintenanceEntry.Create().SetEntityID(host.ID).SetName("Existing workshop booking").
					SetScheduledDate(types.DateFromString(appointmentDay).Time()).Save(sc)
				require.NoError(t, err)
				entryID = entry.ID
				appointment, err := prior.client.ServiceAppointment.Create().SetEntityID(host.ID).SetEntryID(entryID).Save(sc)
				require.NoError(t, err)
				appointmentID = appointment.ID
				err = prior.client.ServiceAppointmentTarget.Create().SetAppointmentID(appointmentID).SetScheduleRevisionID(revisionID).
					SetBaselineKind(serviceappointmenttarget.BaselineKindStarting).SetSlot(1).SetTargetOrder(0).Exec(sc)
				require.NoError(t, err)
			})
			booking, err := f.svc.Garage.ServiceAppointment(sc, host.ID, appointmentID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, booking.Targets, 1)
			require.Equal(t, revisionID, booking.Targets[0].Occurrence.RevisionID)
			require.Equal(t, entryID, booking.EntryID)
			require.True(t, booking.Targets[0].Available)
		})
	}
}

func checkMountedUsageThroughToday(t *testing.T, f garageFixture) {
	t.Helper()
	g := f.svc.Garage
	sc, _ := usageFixture(t, f)
	host := newGaragePartItem(t, f, sc, "Bike with a confirmed meter", 1)
	wheel := newGaragePartItem(t, f, sc, "Wheel with one reading", 1)
	tire := newGaragePartItem(t, f, sc, "Nested tire", 1)
	now := time.Date(2025, 2, 21, 18, 0, 0, 0, time.UTC)
	const measure = "Mounted distance"
	settings := repo.MeterUpdate{RequestKey: "primary-road-meter", MeterSettings: repo.MeterSettings{Name: measure, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true}}
	roadMeter, err := g.SaveMeter(sc, host.ID, uuid.Nil, settings, now)
	require.NoError(t, err)
	settings.RequestKey = "lone-wheel-reading"
	wheelMeter, err := g.SaveMeter(sc, wheel.ID, uuid.Nil, settings, now)
	require.NoError(t, err)
	const start, remove, refit, today = "2025-02-01", "2025-02-03", "2025-02-20", "2025-02-21"
	readings := make(map[string]uuid.UUID)
	for _, reading := range []struct{ day, miles string }{{start, "10000"}, {remove, "13000"}, {refit, "20000"}, {today, "21000"}} {
		view, err := g.RecordReading(sc, testCounterReading(host.ID, roadMeter.ID, reading.day, reading.miles, "mi", "mounted-use-"+reading.day), now)
		require.NoError(t, err)
		readings[reading.day] = view.ID
	}
	_, err = g.RecordReading(sc, testCounterReading(wheel.ID, wheelMeter.ID, start, "100", "mi", "only-wheel-reading"), now)
	require.NoError(t, err)
	_, err = g.SaveComponent(sc, tire.ID, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "nested-prior-use"},
		Kind: "part", Origin: garage.OriginUnknown, Confidence: testServiceUnknown,
		PriorUsage: []repo.ComponentPriorUsage{{Measure: measure, Dimension: garage.Distance, Value: "500", Unit: "mi"}}}, now)
	require.NoError(t, err)
	fit := func(key string, part, host uuid.UUID, day string, links []repo.InstallationReadingInput) repo.InstallationView {
		t.Helper()
		action, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: key, Changes: []repo.InstallationChangeInput{
			{Kind: garage.FitPart, PartID: part, HostID: &host, At: garage.UsagePoint{Date: day, Order: 1}, FitReadings: links},
		}}, false, now)
		require.NoError(t, err)
		return action.Changes[0]
	}
	fit("inside-wheel", tire.ID, wheel.ID, start, nil)
	first := fit("fit-wheel", wheel.ID, host.ID, start, []repo.InstallationReadingInput{{MeterID: roadMeter.ID, ReadingID: readings[start]}})
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "store-wheel", Changes: []repo.InstallationChangeInput{
		{Kind: garage.RemovePart, PartID: wheel.ID, InstallationID: &first.ID, ExpectedRevision: first.Revision, At: garage.UsagePoint{Date: remove, Order: 1},
			RemovalReadings: []repo.InstallationReadingInput{{MeterID: roadMeter.ID, ReadingID: readings[remove]}}},
	}}, false, now)
	require.NoError(t, err)
	fit("refit-wheel", wheel.ID, host.ID, refit, []repo.InstallationReadingInput{{MeterID: roadMeter.ID, ReadingID: readings[refit]}})
	view, err := f.repos.Garage.ComponentUsageWithOptions(sc, sc.GID, tire.ID, garage.Distance, measure, "mi", now,
		garage.MountedUsageOptions{PassiveHosts: map[uuid.UUID]bool{wheel.ID: true}})
	require.NoError(t, err)
	require.Equal(t, "4000", view.Known)
	exact, err := garage.NormalizeQuantity(view.Known, "mi", garage.Distance)
	require.NoError(t, err)
	require.Equal(t, exact, view.KnownNormalized)
	require.Equal(t, "km", view.NormalizedUnit)
	require.Equal(t, today, view.Through.Date)
	require.NotNil(t, view.Prior)
	require.Equal(t, "500", view.Prior.Value)
	require.Empty(t, view.GapPeriods)
	require.Len(t, view.StoredPeriods, 1)
	require.Equal(t, remove, view.StoredPeriods[0].Start.Date)
	require.Equal(t, refit, view.StoredPeriods[0].End.Date)
}

func checkReconcileStockDate(t *testing.T, f garageFixture, sc Context, host repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	supply := newGaragePartItem(t, f, sc, "Supply with reported use", 2)
	line := serviceLine("engine_oil.replace", nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	const from = "2025-02-18"
	record := repo.HistoricalServiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "reported-stock-use"},
		Title: "Reported use", HistoricalDate: garage.HistoricalDate{Precision: "range", DateFrom: from, DateTo: "2025-02-25"},
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Confidence: testServiceReported,
		Provenance: testInvoiceSource, Lines: []repo.ServiceLineInput{line}}
	stored, err := g.SaveHistoricalService(sc, host.ID, uuid.Nil, record, usageTestNow)
	require.NoError(t, err)
	item, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, supply.ID)
	require.NoError(t, err)
	update, err := item.AsUpdate()
	require.NoError(t, err)
	update.SoldDate = types.DateFromString("2025-02-17")
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.NoError(t, err)
	_, err = g.ReconcileHistoricalService(sc, host.ID, stored.ID, repo.ReconcileServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "reconcile-unchanged-date-after-sale", ExpectedRevision: stored.Revision}, Date: from,
	}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
	update.SoldDate = types.DateFromString("2025-02-20")
	update.Archived = true
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.NoError(t, err)

	record.ServiceCommand = repo.ServiceCommand{RequestKey: "move-reported-stock-use", ExpectedRevision: stored.Revision}
	record.DateFrom = "2025-02-21"
	record.Lines[0].LineID, record.Lines[0].Stock = &stored.Lines[0].ID, nil
	_, err = g.SaveHistoricalService(sc, host.ID, stored.ID, record, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	reconcile := repo.ReconcileServiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "reconcile-stock-after-sale", ExpectedRevision: stored.Revision}, Date: "2025-02-21"}
	_, err = g.ReconcileHistoricalService(sc, host.ID, stored.ID, reconcile, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	unchanged, err := g.HistoricalService(sc, host.ID, stored.ID)
	require.NoError(t, err)
	require.Nil(t, unchanged.ReconciledVisitID)
	require.Equal(t, from, unchanged.DateFrom)
	reconcile.RequestKey, reconcile.Date = "reconcile-stock-before-sale", "2025-02-19"
	visit, err := g.ReconcileHistoricalService(sc, host.ID, stored.ID, reconcile, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, stored.Lines[0].Stock, visit.Lines[0].Stock)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
}

func checkStockDateCorrections(t *testing.T, f garageFixture, sc Context, host repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	supply := newGaragePartItem(t, f, sc, "Supply sold after its first use", 2)
	line := serviceLine("engine_oil.replace", nil)
	uses := []repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	line.Stock = &uses
	in := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "first-dated-stock-use"},
		Title: "First stock use", Date: "2025-02-18", ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown},
		Lines: []repo.ServiceLineInput{line}}
	before, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)
	storedSupply, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, supply.ID)
	require.NoError(t, err)
	update, err := storedSupply.AsUpdate()
	require.NoError(t, err)
	update.SoldDate = types.DateFromString("2025-02-20")
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.NoError(t, err)

	in.Date = "2025-02-21"
	in.ExpectedRevision = before.Revision
	in.Lines[0].LineID = &before.Lines[0].ID
	for _, stock := range []*[]repo.ServiceStockUse{nil, &uses} {
		in.RequestKey = uuid.NewString()
		in.Lines[0].Stock = stock
		for _, preview := range []bool{true, false} {
			_, err := g.SaveServiceVisit(sc, host.ID, before.ID, in, preview, usageTestNow)
			require.ErrorIs(t, err, garage.ErrStockConflict)
		}
	}
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
	stored, err := g.ServiceVisit(sc, host.ID, before.ID)
	require.NoError(t, err)
	require.Equal(t, before.Revision, stored.Revision)
	require.Equal(t, before.Date, stored.Date)

	in.Date, in.RequestKey = "2025-02-17", "correct-stock-use-day"
	_, err = g.SaveServiceVisit(sc, host.ID, before.ID, in, true, usageTestNow)
	require.NoError(t, err)
	corrected, err := g.SaveServiceVisit(sc, host.ID, before.ID, in, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, in.Date, corrected.Date)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)

	update.Archived = true
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.NoError(t, err)
	in.RequestKey, in.ExpectedRevision, in.Title = "edit-old-stock-note", corrected.Revision, "Clarify earlier work"
	in.Date = "2025-02-16"
	edited, err := g.SaveServiceVisit(sc, host.ID, before.ID, in, false, usageTestNow)
	require.NoError(t, err)
	in.RequestKey, in.ExpectedRevision = "new-debit-from-archived-stock", edited.Revision
	in.Lines[0].Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1.25"}}
	_, err = g.SaveServiceVisit(sc, host.ID, before.ID, in, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	in.RequestKey, in.ExpectedRevision, in.Date = "undo-old-stock-use", edited.Revision, "2025-02-21"
	in.Lines[0].Stock = &[]repo.ServiceStockUse{}
	_, err = g.SaveServiceVisit(sc, host.ID, before.ID, in, true, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 1)
	_, err = g.SaveServiceVisit(sc, host.ID, before.ID, in, false, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 2)
	ledger, err := f.client.GarageStockMovement.Query().Where(garagestockmovement.ItemID(supply.ID)).Count(sc)
	require.NoError(t, err)
	require.Equal(t, 2, ledger)
}

func checkSupplyHistoryExclusivity(t *testing.T, f garageFixture, sc Context, host repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	item := newGaragePartItem(t, f, sc, "Exclusively tracked supply", 2)
	line := serviceLine("engine_oil.replace", nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: item.ID, Quantity: "1"}}
	const day = "2025-02-18"
	visit := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "stock-exclusive-visit"}, Title: "Use one supply unit", Date: day,
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line}}
	_, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, item.ID, 1)

	meter := repo.MeterUpdate{RequestKey: "exclusive-meter", MeterSettings: repo.MeterSettings{Name: "Counter", Dimension: garage.Cycles, Mode: garage.Counter, DisplayUnit: "cycles"}}
	_, err = g.SaveMeter(sc, item.ID, uuid.Nil, meter, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: "motorcycle", RequestKey: "exclusive-profile"}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	visit.Lines, visit.RequestKey = nil, "exclusive-service"
	_, err = g.SaveServiceVisit(sc, item.ID, uuid.Nil, visit, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveHistoricalService(sc, item.ID, uuid.Nil, repo.HistoricalServiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "exclusive-history"},
		Title: "Conflicting history", ServiceCost: visit.ServiceCost, HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: day, DateTo: day},
		Confidence: testServiceReported, Provenance: "seller"}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveEquipmentRole(sc, item.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "exclusive-role"},
		Component: "filter", Name: "Conflicting role"}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveComponent(sc, item.ID, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "exclusive-component"},
		Kind: "part", Origin: garage.OriginUnknown, Confidence: testServiceUnknown}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{RequestKey: "exclusive-plan",
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Conflicting schedule", Basis: garage.ServicePlanPreventive, Enabled: true}}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: "exclusive-context",
		ScheduleContextSettings: repo.ScheduleContextSettings{Name: "Conflicting event", Date: day, Kind: "event"}}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveScheduleCondition(sc, item.ID, uuid.Nil, repo.ScheduleConditionUpdate{RequestKey: "exclusive-condition",
		ScheduleConditionSettings: repo.ScheduleConditionSettings{Date: day, Signal: "wear", Verified: true}}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveCatalogObservation(sc, item.ID, uuid.New(), repo.CatalogObservationUpdate{ObservedOn: day,
		Make: "Fixture", Model: "Part", Confidence: testCatalogObserved, RequestKey: "exclusive-catalog-observation"}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, err = g.SaveServiceAppointment(sc, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{RequestKey: "exclusive-booking",
		Name: "Conflicting booking", ScheduledDate: day, Targets: []garage.ServiceOccurrenceKey{{RevisionID: uuid.New()}}}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	role, err := g.SaveEquipmentRole(sc, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "stock-test-slot"},
		Component: "speaker", Name: "Stock exclusion test slot"}, usageTestNow)
	require.NoError(t, err)
	comp := repo.CompatibilityInput{ServiceCommand: repo.ServiceCommand{RequestKey: "exclusive-compatibility-part"}, HostID: host.ID,
		RoleID: role.ID, State: garage.FitCompatible, Source: "owner"}
	_, err = g.SaveCompatibility(sc, item.ID, uuid.Nil, comp, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	comp.RequestKey, comp.AdapterID = "exclusive-compatibility-adapter", &item.ID
	component := newGaragePartItem(t, f, sc, "Physical compatibility example", 1)
	_, err = g.SaveCompatibility(sc, component.ID, uuid.Nil, comp, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	_, _, err = f.repos.Garage.Command(sc, sc.GID, false, usageTestNow, repo.GarageCommand{Caller: "test", Name: "test-correction", Key: "exclusive", Digest: "same"},
		func(tx *ent.Tx) (string, error) {
			_, err := repo.NewCorrection(sc, tx, sc.GID, item.ID, uuid.Nil, "Test", "Test correction", "old", "new", usageTestNow)
			return "", err
		})
	require.ErrorIs(t, err, garage.ErrStockConflict)

	physical := newGaragePartItem(t, f, sc, "Single part with history", 1)
	meter.RequestKey = "physical-meter"
	_, err = g.SaveMeter(sc, physical.ID, uuid.Nil, meter, usageTestNow)
	require.NoError(t, err)
	visit.RequestKey = "physical-as-stock"
	line.Stock = &[]repo.ServiceStockUse{{ItemID: physical.ID, Quantity: "1"}}
	visit.Lines = []repo.ServiceLineInput{line}
	_, err = g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	checkGarageStockBalance(t, f, sc, physical.ID, 1)

	conflict := newGaragePartItem(t, f, sc, "Cannot install and consume together", 2)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: conflict.ID, Quantity: "1"}}
	line.PartActions = []repo.ServicePartAction{{Kind: garage.FitPart, Order: 1, PartID: &conflict.ID}}
	visit.Lines, visit.RequestKey = []repo.ServiceLineInput{line}, "same-transaction-stock-and-fit"
	_, err = g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	checkGarageStockBalance(t, f, sc, conflict.ID, 2)
}

func checkInstallDuringService(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	role, err := g.SaveEquipmentRole(sc, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m6-service-role"}, Component: testGarageBrakePad, Position: testGarageFront, Name: "Front brake pads",
	}, usageTestNow)
	require.NoError(t, err)
	line := serviceLine("brake_pad.replace", nil)
	line.RoleID = &role.ID
	line.PartActions = []repo.ServicePartAction{{Kind: garage.FitPart, Order: 1, NewPart: &repo.NewServicePart{Name: "Service-created front pads"}}}
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	visit := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "m6-atomic-service-fit"}, Title: "Replace pads", Date: "2025-02-15",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line}}
	_, err = g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, true, usageTestNow)
	require.NoError(t, err)
	count, err := f.client.Entity.Query().Where(entity.Name("Service-created front pads")).Count(sc)
	require.NoError(t, err)
	require.Zero(t, count)
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	saved, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 3)
	part, err := f.client.Entity.Query().Where(entity.Name("Service-created front pads")).Only(sc)
	require.NoError(t, err)
	require.Positive(t, part.AssetID)
	page, err := g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 1)
	require.Equal(t, saved.Lines[0].ID, *page.Installations[0].FitLineID)
	audit, err := f.client.GarageInstallationAction.Get(sc, *page.Installations[0].ActionID)
	require.NoError(t, err)
	require.Equal(t, sc.User.Name, audit.ActorLabel)
	removal := repo.ServiceCommand{RequestKey: "remove-service-with-installation", ExpectedRevision: saved.Revision}
	require.ErrorIs(t, g.DeleteServiceVisit(sc, host.ID, saved.ID, removal, usageTestNow), garage.ErrInstallationConflict)
	checkGarageStockBalance(t, f, sc, supply.ID, 3)
	inspect := serviceLine("brake_pad.inspect", nil)
	inspect.RoleID = &role.ID
	inspect.PhysicalTarget = &repo.ServiceComponentTarget{PartID: part.ID, InstallationID: &page.Installations[0].ID}
	visit.Date, visit.Title, visit.RequestKey, visit.Lines = "2025-02-16", "Inspect fitted pads", "m6-inspect-physical-part", []repo.ServiceLineInput{inspect}
	checked, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, inspect.PhysicalTarget, checked.Lines[0].PhysicalTarget)
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "undo-fit-with-later-service",
		UndoOfID: page.Installations[0].ActionID, Reason: "Would invalidate dependent inspection"}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func newGaragePartItem(t *testing.T, f garageFixture, sc Context, name string, quantity float64) repo.EntityOut {
	t.Helper()
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: quantity})
	require.NoError(t, err)
	return item
}

func checkPartsStockService(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	line := serviceLine("engine_oil.replace", nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1.125", ExistingPurchase: true}}
	in := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "m6-stock-first"}, Title: "Stock service", Date: "2025-02-01",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: "no_charge", Currency: "USD", TotalMinor: new(int64)},
		Lines:       []repo.ServiceLineInput{line}}
	legacyDate := time.Date(testLegacyDateYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, f.client.Entity.UpdateOneID(supply.ID).SetPurchaseDate(legacyDate).Exec(repo.FixtureCtx(sc)))
	_, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, true, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockInput)
	require.NoError(t, f.client.Entity.UpdateOneID(supply.ID).SetPurchaseDate(time.Time{}).SetPurchasePrice(20).Exec(repo.FixtureCtx(sc)))
	_, err = g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, true, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	visit, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)
	duplicate, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, visit.ID, duplicate.ID)
	require.Equal(t, "1.125", (*visit.Lines[0].Stock)[0].Quantity)
	checkGarageStockBalance(t, f, sc, supply.ID, 2.875)
	line.LineID = &visit.Lines[0].ID
	in.Lines = []repo.ServiceLineInput{line}
	in.ExpectedRevision = visit.Revision
	in.RequestKey = "m6-stock-edit"
	(*line.Stock)[0].Quantity = "4.125"
	_, err = g.SaveServiceVisit(sc, host.ID, visit.ID, in, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	checkGarageStockBalance(t, f, sc, supply.ID, 2.875)
	(*line.Stock)[0].Quantity = "2"
	updated := updatePartsStockConcurrently(t, g, sc, host.ID, visit.ID, in)
	require.Equal(t, visit.Lines[0].ID, updated.Lines[0].ID)
	checkGarageStockBalance(t, f, sc, supply.ID, 2)
	remove := repo.ServiceCommand{RequestKey: "m6-stock-delete", ExpectedRevision: updated.Revision}
	require.NoError(t, g.DeleteServiceVisit(sc, host.ID, visit.ID, remove, usageTestNow))
	require.NoError(t, g.DeleteServiceVisit(sc, host.ID, visit.ID, remove, usageTestNow))
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	ledger, err := f.client.GarageStockMovement.Query().Where(garagestockmovement.GroupID(sc.GID)).All(sc)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	for _, row := range ledger {
		require.Nil(t, row.LineID)
		require.Equal(t, visit.Lines[0].ID, row.SourceLineID)
	}
}

func updatePartsStockConcurrently(t *testing.T, g *GarageService, sc Context, host, id uuid.UUID, in repo.ServiceVisitInput) repo.ServiceVisit {
	t.Helper()
	type attempt struct {
		visit repo.ServiceVisit
		err   error
	}
	result := make(chan attempt, 2)
	for _, key := range []string{in.RequestKey, in.RequestKey + "-competing"} {
		go func(key string) {
			input := in
			input.RequestKey = key
			visit, err := g.SaveServiceVisit(sc, host, id, input, false, usageTestNow)
			result <- attempt{visit, err}
		}(key)
	}
	first, second := <-result, <-result
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, repo.ErrServiceRevision)
	return first.visit
}

func checkGarageStockBalance(t *testing.T, f garageFixture, sc Context, id uuid.UUID, balance float64) {
	t.Helper()
	item, err := f.client.Entity.Get(sc, id)
	require.NoError(t, err)
	require.InDelta(t, balance, item.Quantity, 0.00000001)
}

func checkPartsInstallations(t *testing.T, f garageFixture, sc Context, host, part repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	other := newGaragePartItem(t, f, sc, "Second host", 1)
	legacyDate := time.Date(testLegacyDateYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, f.client.Entity.UpdateOneID(part.ID).SetSoldDate(legacyDate).Exec(repo.FixtureCtx(sc)))
	fit := repo.InstallationCommandInput{RequestKey: "m6-fit", Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: part.ID, HostID: &host.ID, At: garage.UsagePoint{Date: "2025-02-10", Order: 1}},
	}}
	preview, err := g.ChangeInstallations(sc, fit, true, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, preview.ID)
	page, err := g.Installations(sc, host.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Empty(t, page.Installations)
	result, err := g.ChangeInstallations(sc, fit, false, usageTestNow)
	require.NoError(t, err)
	require.NoError(t, f.client.Entity.UpdateOneID(part.ID).SetSoldDate(time.Time{}).Exec(repo.FixtureCtx(sc)))
	require.Len(t, result.Changes, 1)
	current := result.Changes[0]
	move := repo.InstallationCommandInput{RequestKey: "m6-transfer", Changes: []repo.InstallationChangeInput{
		{Kind: garage.TransferPart, PartID: part.ID, HostID: &other.ID, InstallationID: &current.ID,
			ExpectedRevision: current.Revision, At: garage.UsagePoint{Date: "2025-02-12", Order: 1}},
	}}
	moved, err := g.ChangeInstallations(sc, move, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, moved.Changes, 2)
	undoFit := repo.InstallationCommandInput{RequestKey: "m6-undo-fit", UndoOfID: result.ID, Reason: "Incorrect part"}
	_, err = g.ChangeInstallations(sc, undoFit, true, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	undo := repo.InstallationCommandInput{RequestKey: "m6-undo", UndoOfID: moved.ID, Reason: "Incorrect vehicle"}
	undone, err := g.ChangeInstallations(sc, undo, false, usageTestNow)
	require.NoError(t, err)
	duplicate, err := g.ChangeInstallations(sc, undo, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, undone.ID, duplicate.ID)
	undoFitPreview, err := g.ChangeInstallations(sc, undoFit, true, usageTestNow)
	require.NoError(t, err)
	require.Len(t, undoFitPreview.Changes, 1)
	require.True(t, undoFitPreview.Changes[0].Voided)
	page, err = g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 2)
	for _, installed := range page.Installations {
		if installed.HostID == host.ID {
			require.Nil(t, installed.End)
			require.False(t, installed.Voided)
			require.Equal(t, result.ID, installed.UndoActionID)
		} else {
			require.True(t, installed.Voided)
			require.Nil(t, installed.UndoActionID)
		}
	}
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, part.ID, true), repo.ErrPartsHistory)
}

func checkHistoricalComponentBounds(t *testing.T, f garageFixture, sc Context, host, part repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	page, err := g.Installations(sc, host.ID, uuid.Nil, 20)
	require.NoError(t, err)
	var partFit uuid.UUID
	for _, row := range page.Installations {
		if row.PartID == part.ID {
			partFit = row.ID
		}
	}
	require.NotEqual(t, uuid.Nil, partFit)
	oil := serviceLine("engine_oil.replace", nil)
	oil.PhysicalTarget = &repo.ServiceComponentTarget{PartID: part.ID, InstallationID: &partFit}
	input := repo.HistoricalServiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "component-reported-work"},
		Title: "Service on the installed component", HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: "2025-02-11", DateTo: "2025-02-11"},
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Confidence: testServiceReported, Provenance: testInvoiceSource, Lines: []repo.ServiceLineInput{oil}}
	work, err := g.SaveHistoricalService(sc, host.ID, uuid.Nil, input, usageTestNow)
	require.NoError(t, err)
	input.ServiceCommand = repo.ServiceCommand{RequestKey: "exclude-installation-from-reported-work", ExpectedRevision: work.Revision}
	input.Lines[0].LineID = &work.Lines[0].ID
	input.Lines[0].PhysicalTarget = nil
	input.HistoricalDate = garage.HistoricalDate{Precision: "year", DateFrom: "2024-01-01", DateTo: "2024-12-31"}
	_, err = g.SaveHistoricalService(sc, host.ID, work.ID, input, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	input.RequestKey = "component-reported-work-overlap"
	input.HistoricalDate = garage.HistoricalDate{Precision: "year", DateFrom: "2025-01-01", DateTo: "2025-12-31"}
	changed, err := g.SaveHistoricalService(sc, host.ID, work.ID, input, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, &repo.ServiceComponentTarget{PartID: part.ID, InstallationID: &partFit}, changed.Lines[0].PhysicalTarget)
}

func checkRoleAndSaleReview(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	car := newGaragePartItem(t, f, sc, "Sale checklist vehicle", 1)
	factory := newGaragePartItem(t, f, sc, "Factory speaker in storage", 1)
	spare := newGaragePartItem(t, f, sc, "Spare key", 1)
	for _, input := range []struct {
		part repo.EntityOut
		data repo.ComponentInput
	}{
		{factory, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "original-for-sale"}, Kind: "part", Origin: garage.OriginFactory, Confidence: "confirmed", Source: "Factory receipts", OriginalHostID: &car.ID}},
		{spare, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "key-for-sale"}, Kind: "key", Origin: garage.OriginUnknown, Confidence: testServiceUnknown, DesignatedHostID: &car.ID}},
	} {
		_, err := g.SaveComponent(sc, input.part.ID, input.data, usageTestNow)
		require.NoError(t, err)
	}
	record, err := car.AsUpdate()
	require.NoError(t, err)
	record.SoldDate = types.DateFromString("2025-04-01")
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, record)
	require.ErrorIs(t, err, repo.ErrPartsSale)
	record.GarageSaleKeeps = []repo.RetainedComponent{{PartID: factory.ID, Revision: 1}, {PartID: spare.ID, Revision: 1}}
	for index, name := range []string{"Left speaker", "Right speaker"} {
		role, err := g.SaveEquipmentRole(sc, car.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: name}, Name: name, Component: "speaker"}, usageTestNow)
		require.NoError(t, err)
		part := newGaragePartItem(t, f, sc, name, 1)
		installed, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "fit-" + name, Changes: []repo.InstallationChangeInput{
			{Kind: garage.FitPart, PartID: part.ID, HostID: &car.ID, RoleID: &role.ID, At: garage.UsagePoint{Date: "2025-03-03", Order: index + 1}},
		}}, false, usageTestNow)
		require.NoError(t, err)
		record.GarageSaleIncludes = append(record.GarageSaleIncludes, repo.RetainedInstallation{ID: installed.Changes[0].ID, Revision: 1})
		if index == 0 {
			nested := newGaragePartItem(t, f, sc, "Speaker crossover inside assembly", 1)
			_, err := g.SaveComponent(sc, nested.ID, repo.ComponentInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "nested-sale-component"},
				Kind:           "part", Origin: garage.OriginUnknown, Confidence: testServiceUnknown, DesignatedHostID: &car.ID,
			}, usageTestNow)
			require.NoError(t, err)
			_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "fit-nested-sale-component", Changes: []repo.InstallationChangeInput{
				{Kind: garage.FitPart, PartID: nested.ID, HostID: &part.ID, At: garage.UsagePoint{Date: "2025-03-04", Order: 1}},
			}}, false, usageTestNow)
			require.NoError(t, err)
		}
	}
	record.GarageSaleKeeps[0].Revision = 2
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, record)
	require.ErrorIs(t, err, repo.ErrPartsSale)
	record.GarageSaleKeeps[0].Revision = 1
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, record)
	require.NoError(t, err)
}

func checkSupplyHistoryRace(t *testing.T, f garageFixture, sc Context, host repo.EntityOut) {
	t.Helper()
	item := newGaragePartItem(t, f, sc, "Concurrent type claim", 1)
	line := serviceLine("engine_oil.replace", nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: item.ID, Quantity: "0.5"}}
	visit := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "race-stock"}, Title: "Use half a supply unit", Date: "2025-02-18",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line}}
	meter := repo.MeterUpdate{RequestKey: "race-meter", MeterSettings: repo.MeterSettings{Name: "Counter", Dimension: garage.Cycles, Mode: garage.Counter, DisplayUnit: "cycles"}}
	stockResult, meterResult := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.svc.Garage.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
		stockResult <- err
	}()
	go func() {
		_, err := f.svc.Garage.SaveMeter(sc, item.ID, uuid.Nil, meter, usageTestNow)
		meterResult <- err
	}()
	stockErr, meterErr := <-stockResult, <-meterResult
	if stockErr == nil {
		require.ErrorIs(t, meterErr, repo.ErrGarageIdentity)
		checkGarageStockBalance(t, f, sc, item.ID, 0.5)
	} else {
		require.NoError(t, meterErr)
		require.ErrorIs(t, stockErr, garage.ErrStockConflict)
		checkGarageStockBalance(t, f, sc, item.ID, 1)
	}
}

func checkPartsRoundTrip(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(sc, "Restored parts", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	archive, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	key := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), archive, nil))
	importJob, err := f.repos.Exports.CreateImport(sc, dst.ID, key, int64(len(archive)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, dst.ID, sc.UID, importJob.ID)
	result, err := f.repos.Exports.Get(sc, dst.ID, importJob.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	copyOfHost, err := f.client.Entity.Query().Where(entity.Name(host.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	copyOfSupply, err := f.client.Entity.Query().Where(entity.Name(supply.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	require.InDelta(t, 4.0, copyOfSupply.Quantity, 0.00000001)
	dest := sc
	dest.GID = dst.ID
	page, err := f.svc.Garage.Installations(dest, copyOfHost.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 1)
	require.Equal(t, copyOfHost.ID, page.Installations[0].HostID)
	ledger, err := f.client.GarageStockMovement.Query().Where(garagestockmovement.GroupID(dst.ID), garagestockmovement.ItemID(copyOfSupply.ID)).All(sc)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	for _, row := range ledger {
		require.Equal(t, copyOfSupply.ID, row.ItemID)
		require.Equal(t, ledger[0].SourceLineID, row.SourceLineID)
	}
}

func checkSupersededInstallationRestore(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	host := newGaragePartItem(t, f, sc, "Host with superseded installation evidence", 1)
	alternate := newGaragePartItem(t, f, sc, "Host for reversed transfer", 1)
	part := newGaragePartItem(t, f, sc, "Part with corrected installation evidence", 1)
	meter, err := g.SaveMeter(sc, host.ID, uuid.Nil, repo.MeterUpdate{
		RequestKey: "installation-archive-meter",
		MeterSettings: repo.MeterSettings{
			Name: "Fitting odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi",
		},
	}, usageTestNow)
	require.NoError(t, err)
	start := garage.UsagePoint{Date: "2025-02-10", Order: 1}
	reading, err := g.RecordReading(sc, testCounterReading(host.ID, meter.ID, start.Date, "100", "mi", "old-fit-reading"), usageTestNow)
	require.NoError(t, err)
	fit := repo.InstallationChangeInput{
		Kind: garage.FitPart, PartID: part.ID, HostID: &host.ID, At: start,
		FitReadings: []repo.InstallationReadingInput{{MeterID: meter.ID, ReadingID: reading.ID}},
	}
	change := func(key, reason string, changes ...repo.InstallationChangeInput) repo.InstallationActionView {
		t.Helper()
		result, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{
			RequestKey: key, Reason: reason, Changes: changes,
		}, false, usageTestNow)
		require.NoError(t, err)
		return result
	}
	undo := func(key string, id *uuid.UUID) {
		t.Helper()
		_, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{
			RequestKey: key, Reason: "Correct the selected relationship", UndoOfID: id,
		}, false, usageTestNow)
		require.NoError(t, err)
	}
	fitted := change("initial-fit-with-evidence", "", fit)
	current := fitted.Changes[0]
	moved := change("transfer-before-stacked-undo", "", repo.InstallationChangeInput{
		Kind: garage.TransferPart, PartID: part.ID, HostID: &alternate.ID, InstallationID: &current.ID,
		ExpectedRevision: current.Revision, At: garage.UsagePoint{Date: "2025-02-13", Order: 1},
	})
	undo("undo-archived-transfer", moved.ID)
	undo("undo-archived-original-fit", fitted.ID)

	// Once the original fit is voided, its reading can be corrected without
	// changing the archived evidence that describes the original observation.
	correction := testCounterReading(host.ID, meter.ID, "2025-02-11", "100", "mi", "correct-superseded-reading")
	correction.ReadingID = reading.ID
	correction.Update.ExpectedRevision = reading.Revision
	correction.Update.Reason = "Correct the observation date shown on the receipt"
	_, err = g.RecordReading(sc, correction, usageTestNow)
	require.NoError(t, err)
}
