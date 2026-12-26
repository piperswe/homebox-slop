package services

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	m13Classic        = "Fixture classic automobile"
	m13Bicycle        = "Gravel bicycle"
	m13Fork           = "Fixture transferred fork"
	m13PrivateNote    = "Fixture private repair notes"
	m13PrivateStation = "Fixture private station"
)

func TestGarageReleaseMultiyear(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			src := newGarageFixture(t, driver, dsn, 0)
			sc, generator := usageFixture(t, src)
			for index := range garageReleaseVehicles {
				item, _ := seedReleaseVehicle(t, src, sc, index)
				if index == 0 {
					addReleaseOwnerPlans(t, src, sc, item.ID)
				}
			}
			checkBikeWheelsetChanges(t, src, sc)
			bicycle := releaseFindItem(t, src, sc, m13Bicycle)
			seedM13Transfer(t, src, sc, bicycle, generator.ID)
			seedM13WinterMotorcycle(t, src, sc)
			seedM13EngineSwap(t, src, sc)
			seedM13StoredHub(t, src, sc, bicycle)
			seedM13CatalogRevision(t, src, sc, bicycle)
			seedM13SeasonalTires(t, src, sc)
			activeCar := releaseFindItem(t, src, sc, m13SeasonalCar)
			_, err := src.svc.Garage.SaveEnergy(sc, activeCar, uuid.Nil, testEnergyUpdate(4, "1", false, "m13-active-fill"), usageTestNow)
			require.NoError(t, err)
			seedM13Classic(t, src, sc)
			original := verifyM13Multiyear(t, src, sc)
			oldID := releaseFindItem(t, src, sc, m13Classic)
			data := exportReminderFixture(t, src, sc)
			require.Equal(t, original, verifyM13Multiyear(t, src.restart(), sc))
			dst, dc := restoreM13Multiyear(t, driver, data, original)
			require.NotEqual(t, oldID, releaseFindItem(t, dst, dc, m13Classic))
			if dir := os.Getenv("HOMEBOX_GARAGE_RELEASE_FIXTURE_OUT"); dir != "" {
				writeM13FixtureFile(t, filepath.Join(dir, driver+"-archive.zip"), data)
				writeM13FixtureFile(t, filepath.Join(dir, driver+"-buyer.html"), []byte(original))
			}
		})
	}
}

func TestGarageReleaseOperatorRestore(t *testing.T) {
	dir := os.Getenv("HOMEBOX_GARAGE_RELEASE_FIXTURE_IN")
	if dir == "" {
		t.Skip("set HOMEBOX_GARAGE_RELEASE_FIXTURE_IN to the supplied synthetic fixture bundle")
	}
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, driver+"-archive.zip"))
			require.NoError(t, err)
			expected, err := os.ReadFile(filepath.Join(dir, driver+"-buyer.html"))
			require.NoError(t, err)
			restoreM13Multiyear(t, driver, data, string(expected))
		})
	}
}

func writeM13FixtureFile(t *testing.T, path string, data []byte) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = file.Write(data)
	closeErr := file.Close()
	require.NoError(t, err)
	require.NoError(t, closeErr)
}

func restoreM13Multiyear(t *testing.T, driver string, data []byte, expectedBuyer string) (garageFixture, Context) {
	t.Helper()
	dst := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	dc, placeholder := usageFixture(t, dst)
	require.NoError(t, dst.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, placeholder.ID, true))
	result := importReminderFixture(t, dst, dc, data)
	require.Equal(t, "completed", result.Status, result.Error)
	dst = dst.restart()
	require.Equal(t, expectedBuyer, verifyM13Multiyear(t, dst, dc))
	bike := releaseFindItem(t, dst, dc, m13WinterBike)
	foreign, _ := usageFixture(t, dst)
	_, err := dst.svc.Garage.ServiceHistory(foreign, bike, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.Error(t, err)
	verifyM13RestoredEnergyOrdering(t, dst, dc)
	verifyM13ReminderResume(t, dst, dc, bike)
	t.Log("restored source evidence and original blob, reconciled $2,000 net service and $7,000 realized ownership, matched buyer HTML, and resumed reminders without replay")
	return dst, dc
}

func verifyM13RestoredEnergyOrdering(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	car := releaseFindItem(t, f, sc, m13SeasonalCar)
	duplicate := testEnergyUpdate(4, "1", false, "m13-duplicate-after-restore")
	_, err := g.SaveEnergy(sc, car, uuid.Nil, duplicate, usageTestNow)
	require.ErrorIs(t, err, repo.ErrEnergyTimestamp)
	later := duplicate
	later.At = later.At.Add(30 * time.Minute)
	later.RequestKey = "m13-later-after-restore"
	written, err := g.SaveEnergy(sc, car, uuid.Nil, later, usageTestNow)
	require.NoError(t, err)
	period := garage.EnergyPeriod{Stream: garage.Fuel}
	first, err := g.EnergyHistory(sc, car, period, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.Len(t, first.Events, 1)
	require.Equal(t, written.ID, first.Events[0].ID)
	require.NotNil(t, first.NextCursor)
	second, err := g.EnergyHistory(sc, car, period, *first.NextCursor, 1, false)
	require.NoError(t, err)
	require.Len(t, second.Events, 1)
	require.True(t, duplicate.At.Equal(second.Events[0].At))
	require.Equal(t, first.Events[0].LocalDate, second.Events[0].LocalDate)
	require.Nil(t, second.NextCursor)
}

func verifyM13ReminderResume(t *testing.T, f garageFixture, sc Context, bike uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	status, err := g.ReminderStatus(sc)
	require.NoError(t, err)
	require.True(t, status.Paused && status.RestoreReview)
	setupReleaseReminder(t, f, sc, bike)
	now := usageTestNow.Add(48 * time.Hour)
	clock := func() time.Time { return now }
	require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, clock, rejectReleaseDispatch(t), true))
	status, err = g.ReminderStatus(sc)
	require.NoError(t, err)
	require.False(t, status.Paused || status.RestoreReview)
	plans, err := g.ServiceSchedules(sc, bike, now)
	require.NoError(t, err)
	require.Len(t, plans.Plans, 1)
	const name = "Post-restore valve inspection"
	definition, ok := garage.BuiltinOperation("valve_clearance.inspect")
	require.True(t, ok)
	day := plans.Today
	_, err = g.SaveScheduleRule(sc, bike, plans.Plans[0].ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "m13-post-restore-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: name, Confirmed: true, OperationRevision: definition.Revision,
			Target: garage.ServiceTarget{Operation: definition.Key, Effect: definition.Effect}, Mode: string(garage.ServiceRolling),
			Baseline: garage.ServiceDateRange{Earliest: day, Latest: day}, Limits: []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Days: 1}},
		},
	}, now)
	require.NoError(t, err)
	now = now.Add(24 * time.Hour)
	var delivered []string
	send := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		for _, source := range dispatch.Sources {
			delivered = append(delivered, source.Name)
		}
		return reminders.Accepted
	}
	for range 2 {
		require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, clock, send, true))
	}
	require.Equal(t, []string{name}, delivered)
}

func releaseFindItem(t *testing.T, f garageFixture, sc Context, name string) uuid.UUID {
	t.Helper()
	id, err := f.client.Entity.Query().Where(entity.Name(name), entity.HasGroupWith(group.ID(sc.GID))).OnlyID(sc)
	require.NoError(t, err)
	return id
}

func seedM13Transfer(t *testing.T, f garageFixture, sc Context, bicycle, equipment uuid.UUID) {
	t.Helper()
	other := newGaragePartItem(t, f, sc, m13SecondBicycle, 1)
	registerWheelVehicle(t, f, sc, other.ID, catalogBicycle)
	part := newGaragePartItem(t, f, sc, m13Fork, 1)
	g := f.svc.Garage
	role, err := g.SaveEquipmentRole(sc, other.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-replacement-fork-role"},
		Name:           "Suspension fork", Component: "suspension_fork", Position: "front",
	}, usageTestNow)
	require.NoError(t, err)
	firstFit, removal, secondFit := seedM13ForkHours(t, f, sc, bicycle, other.ID)
	start, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{
		RequestKey: "m13-fit-fork", Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: part.ID,
			HostID: &bicycle, At: garage.UsagePoint{Date: "2024-07-01", Order: 1}, FitReadings: firstFit}},
	}, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, start.Changes, 1)
	active := start.Changes[0]
	transfer, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{
		RequestKey: "m13-transfer-fork", Changes: []repo.InstallationChangeInput{{Kind: garage.TransferPart, PartID: part.ID,
			HostID: &other.ID, InstallationID: &active.ID, ExpectedRevision: active.Revision, At: garage.UsagePoint{Date: "2025-07-01", Order: 1},
			RoleID: &role.ID, RemovalReadings: removal, FitReadings: secondFit}},
	}, false, usageTestNow)
	require.NoError(t, err)
	seedM13ForkService(t, f, sc, part.ID, other.ID, role.ID, transfer)
	seedM13ForkInterval(t, f, sc, part.ID)
	seedM13Generator(t, f, sc, equipment)
}

func seedM13Generator(t *testing.T, f garageFixture, sc Context, equipment uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, equipment, uuid.Nil, repo.MeterUpdate{RequestKey: "m13-generator-meter", MeterSettings: repo.MeterSettings{
		Name: "Generator run hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h",
	}}, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(equipment, meter.ID, "2023-09-04", "25", "h", "m13-generator-reading"), usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveHistoricalService(sc, equipment, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-generator-prior"}, Title: "Previous-owner generator service",
		HistoricalDate: garage.HistoricalDate{Precision: "year", DateFrom: "2022-01-01", DateTo: "2022-12-31"},
		Confidence:     "verified", Provenance: "invoice", ServiceCost: garage.ServiceCost{Payer: releasePriorPayer, CostKind: testServiceActual,
			Currency: "usd", TotalMinor: new(int64(3200))}, Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveServiceVisit(sc, equipment, uuid.Nil, repo.ServiceVisitInput{
		Title: "DIY generator oil change", Date: "2023-09-04", ServiceCommand: repo.ServiceCommand{RequestKey: "m13-generator-visit"},
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
}

func seedM13Classic(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	car := newGaragePartItem(t, f, sc, m13Classic, 1)
	g := f.svc.Garage
	_, err := g.SaveVehicle(sc, car.ID, repo.VehicleUpdate{Kind: catalogAutomobile, VIN: fixtureVIN,
		RequestKey: "m13-classic-profile", VehicleDescription: repo.VehicleDescription{ModelYear: new(1986)}}, usageTestNow)
	require.NoError(t, err)
	report, err := g.OwnershipCosts(sc, car.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveOwnershipTransaction(sc, car.ID, repo.OwnershipTransactionInput{Date: "2023-06-01",
		AmountMinor: new(int64(3_000_000)), ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "m13-classic-purchase"}, false, usageTestNow)
	require.NoError(t, err)
	seedM13EnergyAndReadingImport(t, f, sc, car)
	visit := ownershipVisit("Synthetic engine repair", "usd", 215_000)
	visit.Date, visit.RequestKey, visit.Notes = "2025-06-01", "m13-classic-repair", m13PrivateNote
	visit.Lines = []repo.ServiceLineInput{serviceLine("brake_caliper.repair", nil)}
	saved, err := g.SaveServiceVisit(sc, car.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	coverage, err := g.SaveGarageCoverage(sc, car.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-classic-warranty"},
		GarageCoverageFields: repo.GarageCoverageFields{Name: "Fixture repair coverage", Kind: "extended",
			ClaimContact: "m13-private@example.test", WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2027-02-05"}},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveGarageExpense(sc, car.ID, uuid.Nil, repo.GarageExpenseInput{Date: "2025-06-07", Category: garage.CostRepair,
		Kind: garage.ExpenseCredit, AmountMinor: new(int64(20_000)), Title: "Synthetic warranty reimbursement",
		CreditVisitID: &saved.ID, CoverageTermID: &coverage.ID, RequestKey: "m13-classic-reimbursement"}, usageTestNow)
	require.NoError(t, err)
	checklist, err := g.GarageSaleChecklist(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveOwnershipTransaction(sc, car.ID, repo.OwnershipTransactionInput{Date: "2026-08-31", AmountMinor: new(int64(2_500_000)),
		ExpectedUpdatedAt: checklist.UpdatedAt, RequestKey: "m13-classic-sale", ReviewSale: true}, true, usageTestNow)
	require.NoError(t, err)
}

func seedM13EnergyAndReadingImport(t *testing.T, f garageFixture, sc Context, car repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	meter := wheelCounter(t, f, sc, car.ID, "mi")
	_, err := g.RecordReading(sc, testCounterReading(car.ID, meter.ID, "2024-02-28", "99980", "mi", "m13-counter-before"), usageTestNow)
	require.NoError(t, err)
	roll := testCounterReading(car.ID, meter.ID, "2024-02-29", "25", "mi", "m13-counter-rollover")
	roll.Update.Transition = &garage.CounterTransition{Kind: garage.Rollover, Capacity: "100000", Unit: "mi"}
	from, err := g.RecordReading(sc, roll, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "45", from.Known)
	end := testCounterReading(car.ID, meter.ID, "2024-03-05", "335", "mi", "m13-linked-end")
	last, err := g.RecordReading(sc, end, usageTestNow)
	require.NoError(t, err)
	fill := []repo.EnergyUpdate{
		testEnergyUpdate(1, "8", true, "m13-opening-fill"),
		testEnergyUpdate(3, "4", false, "m13-partial-fill"),
		testEnergyUpdate(6, "6", true, "m13-closing-fill"),
	}
	fill[0].ReadingID, fill[2].ReadingID = &from.ID, &last.ID
	fill[2].Station = new(m13PrivateStation)
	for index, price := range []string{"0", "20", "30"} {
		fill[index].Price = &repo.EnergyPriceInput{Amount: &price}
		first, err := g.SaveEnergy(sc, car.ID, uuid.Nil, fill[index], usageTestNow)
		require.NoError(t, err)
		duplicate, err := g.SaveEnergy(sc, car.ID, uuid.Nil, fill[index], usageTestNow)
		require.NoError(t, err)
		require.Equal(t, first.ID, duplicate.ID)
	}
	end.ReadingID, end.Update.ExpectedRevision = last.ID, last.Revision
	end.Update.RawValue, end.Update.RequestKey, end.Update.Reason = "325", "m13-linked-correction", "Checked the original odometer photo"
	_, err = g.RecordReading(sc, end, usageTestNow)
	require.NoError(t, err)
	src := captureAttachmentFixture(t, f, sc, car, "m13-private.csv", []byte(
		"kind,date,value,unit,title,source_id\nreading,2025-07-20,500,mi,,m13-a\nreading,2025-06-15,475,mi,,m13-b\n"))
	draft, err := g.PrepareCaptureCSV(sc, car.ID, CaptureCSVInput{AttachmentID: src}, usageTestNow)
	require.NoError(t, err)
	accepted, err := g.ConfirmCapture(sc, car.ID, draft.ID, CaptureConfirmation{RequestKey: "m13-confirm-csv", Reviewed: true, Decisions: []CaptureDecision{
		{Row: 2, Reading: captureObservation("2025-07-20", "500")}, {Row: 3, Reading: captureObservation("2025-06-15", "475")},
	}}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, accepted.Count)
}

func verifyM13Multiyear(t *testing.T, f garageFixture, sc Context) string {
	t.Helper()
	verifyM13WinterMotorcycle(t, f, sc)
	verifyM13EngineSwap(t, f, sc)
	car := releaseFindItem(t, f, sc, m13Classic)
	g := f.svc.Garage
	catalogCar := releaseFindItem(t, f, sc, "BMW M3")
	multiPlan, err := g.ServiceSchedules(sc, catalogCar, usageTestNow)
	require.NoError(t, err)
	require.Len(t, multiPlan.Plans, 3)
	require.Len(t, multiPlan.Statuses, 5)
	generator := releaseFindItem(t, f, sc, "Generator")
	generatorHistory, err := g.ServiceHistory(sc, generator, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, generatorHistory.Historical, 1)
	require.Equal(t, releasePriorPayer, generatorHistory.Historical[0].Payer)
	require.Equal(t, "2022-12-31", generatorHistory.Historical[0].DateTo)
	require.Len(t, generatorHistory.Visits, 1)
	require.Equal(t, "DIY generator oil change", generatorHistory.Visits[0].Title)
	costs, err := g.OwnershipCosts(sc, car, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "realized", costs.Lifecycle.Basis)
	require.Equal(t, "7000.00", costs.Lifecycle.Ownership[0].Amount)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "2000.00"}}, costs.Totals.Amounts)
	energy, err := g.EnergyHistory(sc, car, garage.EnergyPeriod{Stream: garage.Fuel}, uuid.Nil, 10, false)
	require.NoError(t, err)
	require.Len(t, energy.Events, 3)
	require.Equal(t, "30", energy.Trends[0].Intervals[0].MPGUS)
	warranty, err := g.GarageOwnership(sc, car, usageTestNow)
	require.NoError(t, err)
	require.Len(t, warranty.Warranties, 1)
	entries, err := f.repos.MaintEntry.GetMaintenanceByItemID(sc, sc.GID, car, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.InDelta(t, 2150, entries[0].Cost, 0.00001)
	value, err := f.repos.Value.Report(sc, sc.GID)
	require.NoError(t, err)
	seasonal := releaseFindItem(t, f, sc, m13SeasonalCar)
	valuation := slices.IndexFunc(value.Items, func(item repo.ValueItem) bool { return item.ID == seasonal })
	require.NotEqual(t, -1, valuation)
	require.NotNil(t, value.Items[valuation].Value)
	require.InDelta(t, m13InsuredValue, *value.Items[valuation].Value, 0.00001)
	for _, item := range value.Items {
		require.NotEqual(t, car, item.ID)
	}
	coverage, err := f.repos.Entities.Coverage(sc, sc.GID)
	require.NoError(t, err)
	insured := slices.IndexFunc(coverage.Items, func(item repo.CoverageItem) bool { return item.ID == seasonal })
	require.NotEqual(t, -1, insured)
	require.True(t, coverage.Items[insured].Insured)
	require.InDelta(t, m13InsuredValue, coverage.Items[insured].Value, 0.00001)
	for _, item := range coverage.Items {
		require.NotEqual(t, car, item.ID)
	}
	overview, err := f.repos.Garage.GarageWarrantyOverview(sc, sc.GID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, overview.Warranties, 1)
	require.Equal(t, seasonal, overview.Warranties[0].ItemID)
	require.Equal(t, "2027-02-05", overview.Warranties[0].ExpiresOn)
	tire := releaseFindItem(t, f, sc, m13SeasonalTire)
	tireUse, err := g.ComponentUsage(sc, tire, garage.Distance, "", "mi", usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "4000", tireUse.Known)
	require.Len(t, tireUse.StoredPeriods, 1)
	former, err := g.Vehicles(sc, repo.VehicleQuery{Lifecycle: garage.Former, Limit: 10}, false, false)
	require.NoError(t, err)
	require.Len(t, former.Vehicles, 1)
	require.Equal(t, car, former.Vehicles[0].EntityID)
	bike := releaseFindItem(t, f, sc, m13Bicycle)
	verifyM13StoredHub(t, f, sc, bike)
	verifyM13CatalogRevision(t, f, sc, bike)
	wheels, err := g.TireSets(sc, bike, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, wheels.Positions, 2)
	// The wheel fixture removes the nested tire and tube after checking their fit.
	require.Len(t, wheels.Positions[1].Mounted, 1)
	require.Equal(t, releaseFindItem(t, f, sc, "Gravel rear wheel"), wheels.Positions[1].Mounted[0].PartID)
	for _, name := range []string{"Gravel rear tire", "Gravel rear tube"} {
		id := releaseFindItem(t, f, sc, name)
		history, err := g.Installations(sc, id, uuid.Nil, 10)
		require.NoError(t, err)
		require.True(t, slices.ContainsFunc(history.Installations, func(row repo.InstallationView) bool {
			return row.PartID == id && row.End != nil && row.End.Date == "2025-03-05"
		}))
	}
	fork := releaseFindItem(t, f, sc, m13Fork)
	usage, err := g.ComponentUsage(sc, fork, garage.Duration, m13RidingHours, "h", usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "42", usage.Known)
	require.Nil(t, usage.Prior)
	forkSchedule, err := g.ServiceSchedules(sc, fork, usageTestNow)
	require.NoError(t, err)
	require.Len(t, forkSchedule.Statuses, 1)
	require.NotNil(t, forkSchedule.Statuses[0].Usage)
	require.Equal(t, "8", forkSchedule.Statuses[0].Usage.Remaining)
	installs, err := g.Installations(sc, fork, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, installs.Installations, 2)
	other := releaseFindItem(t, f, sc, m13SecondBicycle)
	var active uuid.UUID
	for _, install := range installs.Installations {
		if install.End == nil {
			require.Equal(t, other, install.HostID)
			require.Equal(t, "Suspension fork", install.RoleName)
			active = install.ID
		} else {
			require.Equal(t, bike, install.HostID)
		}
	}
	work, err := g.ComponentWork(sc, fork, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, work.Work, 1)
	require.Equal(t, other, work.Work[0].HostID)
	require.NotEqual(t, uuid.Nil, active)
	require.Equal(t, &active, work.Work[0].InstallationID)
	partCost, err := g.OwnershipCosts(sc, other, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "95.00"}}, partCost.Totals.Amounts)
	originalHostCost, err := g.OwnershipCosts(sc, bike, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, originalHostCost.Totals.Amounts)
	selection := garage.BuyerHistorySelection{}
	preview, err := g.GarageBuyerHistory(sc, car, selection, usageTestNow)
	require.NoError(t, err)
	data, name, _, err := g.GarageBuyerExport(sc, car, GarageBuyerDownload{BuyerHistorySelection: selection, PreviewToken: preview.PreviewToken}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "service-history.html", name)
	for _, private := range []string{fixtureVIN, m13PrivateStation, m13PrivateNote, "m13-private@example.test", "m13-private.csv"} {
		require.NotContains(t, string(data), private)
	}
	return string(data)
}
