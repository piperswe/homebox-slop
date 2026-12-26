package services

import (
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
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
			seedM13Classic(t, src, sc)
			original := verifyM13Multiyear(t, src, sc)
			oldID := releaseFindItem(t, src, sc, m13Classic)
			data := exportReminderFixture(t, src, sc)
			require.Equal(t, original, verifyM13Multiyear(t, src.restart(), sc))

			dst := newGarageFixture(t, driver, dsn, 0)
			dc, placeholder := usageFixture(t, dst)
			require.NoError(t, dst.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, placeholder.ID, true))
			result := importReminderFixture(t, dst, dc, data)
			require.Equal(t, "completed", result.Status, result.Error)
			dst = dst.restart()
			require.NotEqual(t, oldID, releaseFindItem(t, dst, dc, m13Classic))
			require.Equal(t, original, verifyM13Multiyear(t, dst, dc))
			status, err := dst.svc.Garage.ReminderStatus(dc)
			require.NoError(t, err)
			require.True(t, status.Paused && status.RestoreReview)
		})
	}
}

func releaseFindItem(t *testing.T, f garageFixture, sc Context, name string) uuid.UUID {
	t.Helper()
	id, err := f.client.Entity.Query().Where(entity.Name(name), entity.HasGroupWith(group.ID(sc.GID))).OnlyID(sc)
	require.NoError(t, err)
	return id
}

func seedM13Transfer(t *testing.T, f garageFixture, sc Context, bicycle, equipment uuid.UUID) {
	t.Helper()
	other := newGaragePartItem(t, f, sc, "Fixture spare-frame bicycle", 1)
	registerWheelVehicle(t, f, sc, other.ID, catalogBicycle)
	part := newGaragePartItem(t, f, sc, m13Fork, 1)
	g := f.svc.Garage
	start, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{
		RequestKey: "m13-fit-fork", Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: part.ID,
			HostID: &bicycle, At: garage.UsagePoint{Date: "2024-07-01", Order: 1}}},
	}, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, start.Changes, 1)
	active := start.Changes[0]
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{
		RequestKey: "m13-transfer-fork", Changes: []repo.InstallationChangeInput{{Kind: garage.TransferPart, PartID: part.ID,
			HostID: &other.ID, InstallationID: &active.ID, ExpectedRevision: active.Revision, At: garage.UsagePoint{Date: "2025-07-01", Order: 1}}},
	}, false, usageTestNow)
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
	car := releaseFindItem(t, f, sc, m13Classic)
	g := f.svc.Garage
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
	for _, item := range value.Items {
		require.NotEqual(t, car, item.ID)
	}
	coverage, err := f.repos.Entities.Coverage(sc, sc.GID)
	require.NoError(t, err)
	for _, item := range coverage.Items {
		require.NotEqual(t, car, item.ID)
	}
	former, err := g.Vehicles(sc, repo.VehicleQuery{Lifecycle: garage.Former, Limit: 10}, false, false)
	require.NoError(t, err)
	require.Len(t, former.Vehicles, 1)
	require.Equal(t, car, former.Vehicles[0].EntityID)
	bike := releaseFindItem(t, f, sc, m13Bicycle)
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
	installs, err := g.Installations(sc, fork, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, installs.Installations, 2)
	for _, install := range installs.Installations {
		if install.End == nil {
			require.Equal(t, releaseFindItem(t, f, sc, "Fixture spare-frame bicycle"), install.HostID)
		} else {
			require.Equal(t, bike, install.HostID)
		}
	}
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
