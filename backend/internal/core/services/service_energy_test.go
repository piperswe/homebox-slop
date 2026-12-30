package services

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const dayBeforeEnergyClose = "2024-03-04"

func testEnergyUpdate(day int, quantity string, full bool, key string) repo.EnergyUpdate {
	return repo.EnergyUpdate{
		EnergyMeasurement: garage.EnergyMeasurement{Stream: garage.Fuel, EnergyType: "gasoline", Basis: garage.Dispensed,
			Unit: "gal_us", Quantity: quantity, Full: full},
		At: time.Date(2024, time.March, day, 4, 30, 0, 0, time.UTC), RequestKey: key,
	}
}

func enableEnergyVehicle(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID) {
	t.Helper()
	_, err := f.svc.Garage.SaveVehicle(sc, itemID, repo.VehicleUpdate{
		Kind: catalogAutomobile, RequestKey: "energy-profile-" + itemID.String(),
	}, usageTestNow)
	require.NoError(t, err)
}

func TestEnergyPersistenceDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			var sc Context
			var item repo.EntityOut
			var baseline GarageExpenseView
			f := newGarageFixtureFrom(t, dialect, dsn, 20261231000016, func(f garageFixture) {
				sc, item = usageFixture(t, f)
				enableEnergyVehicle(t, f, sc, item.ID)
				project, err := f.svc.Garage.SaveRestorationProject(sc, item.ID, uuid.Nil, repo.RestorationProjectInput{
					IssueRequest: repo.IssueRequest{RequestKey: "energy-project"},
					Name:         "Restoration fuel budget", Status: "planned",
				}, usageTestNow)
				require.NoError(t, err)
				baseline, err = f.svc.Garage.SaveGarageExpense(sc, item.ID, uuid.Nil, repo.GarageExpenseInput{
					Date: "2024-02-29", Category: garage.CostFuel, Kind: garage.ExpenseCharge,
					Title: "Opening purchase", AmountMinor: new(int64(2400)), RequestKey: "opening-expense", ProjectID: &project.ID,
				}, usageTestNow)
				require.NoError(t, err)
			})
			runEnergyLifecycle(t, f, sc, item, baseline)
		})
	}
}

func runEnergyLifecycle(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, baseline GarageExpenseView) {
	t.Helper()
	svc := f.svc.Garage
	meterInput := repo.MeterUpdate{MeterSettings: repo.MeterSettings{
		Name: "Primary distance", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true,
	}, RequestKey: "energy-meter"}
	meter, err := svc.SaveMeter(sc, item.ID, uuid.Nil, meterInput, usageTestNow)
	require.NoError(t, err)
	start, err := svc.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2024-02-29", "1000", "mi", "start-reading"), usageTestNow)
	require.NoError(t, err)
	lastInput := testCounterReading(item.ID, meter.ID, "2024-03-05", "1300", "mi", "end-reading")
	end, err := svc.RecordReading(sc, lastInput, usageTestNow)
	require.NoError(t, err)
	opening := testEnergyUpdate(1, "8", true, "opening-record")
	opening.ExpenseID, opening.ReadingID, opening.Station = &baseline.ID, &start.ID, new("Private fixture station")
	sources, err := svc.EnergySources(sc, item.ID, opening.Stream, opening.At)
	require.NoError(t, err)
	require.Equal(t, "2024-02-29", sources.Day)
	require.Len(t, sources.Expenses, 1)
	require.Len(t, sources.Readings, 1)
	first, err := svc.SaveEnergy(sc, item.ID, uuid.Nil, opening, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, baseline.ID, first.Expense.ID)
	correctedOpening := opening
	correctedOpening.ExpectedRevision, correctedOpening.RequestKey, correctedOpening.Station = first.Revision, "opening-omit-station", nil
	corrected, err := svc.SaveEnergy(sc, item.ID, first.ID, correctedOpening, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, *opening.Station, corrected.Station)

	partial := testEnergyUpdate(3, "4", false, "partial-record")
	partial.Price = &repo.EnergyPriceInput{Amount: new("0")}
	middle, err := svc.SaveEnergy(sc, item.ID, uuid.Nil, partial, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "0.00", *middle.Expense.Amount)
	closing := testEnergyUpdate(6, "6", true, "closing-record")
	closing.Price, closing.ReadingID = &repo.EnergyPriceInput{Amount: new("18")}, &end.ID
	last, err := svc.SaveEnergy(sc, item.ID, uuid.Nil, closing, usageTestNow)
	require.NoError(t, err)
	retry, err := svc.SaveEnergy(sc, item.ID, uuid.Nil, closing, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, last.ID, retry.ID)
	countExpense := func(want int) {
		t.Helper()
		count, err := f.client.GarageExpense.Query().Where(garageexpense.EntityID(item.ID)).Count(sc)
		require.NoError(t, err)
		require.Equal(t, want, count)
	}
	countExpense(3)
	failedTransaction := errors.New("stop before transaction commit")
	rolledBack := testEnergyUpdate(7, "2", false, "rolled-back-observation")
	_, err = svc.usageCommand(sc, usageTestNow, "energy_test_rollback", rolledBack.RequestKey, rolledBack, func(tx *ent.Tx) (uuid.UUID, error) {
		_, err := f.repos.Garage.ApplyEnergy(sc, tx, sc.GID, item.ID, uuid.Nil, rolledBack, usageTestNow, func(expense repo.GarageExpenseInput) (uuid.UUID, error) {
			return svc.ApplyGarageExpense(sc, tx, sc.GID, item.ID, uuid.Nil, expense, usageTestNow)
		})
		if err != nil {
			return uuid.Nil, err
		}
		return uuid.Nil, failedTransaction
	})
	require.ErrorIs(t, err, failedTransaction)
	countExpense(3)

	read := func(private bool) repo.EnergyPage {
		t.Helper()
		page, err := svc.EnergyHistory(sc, item.ID, garage.EnergyPeriod{Stream: garage.Fuel}, uuid.Nil, 30, private)
		require.NoError(t, err)
		return page
	}
	page := read(false)
	require.Len(t, page.Events, 3)
	require.Equal(t, "30", page.Trends[0].Intervals[0].MPGUS)
	require.Empty(t, page.Events[2].Station)
	require.Equal(t, "Private fixture station", read(true).Events[2].Station)

	// An existing expense can be repriced, retaining its relationship to the stop.
	adjustment := repo.GarageExpenseInput{Date: last.LocalDate, Category: garage.CostFuel, Kind: garage.ExpenseCharge,
		Title: "Adjusted price", AmountMinor: new(int64(2900)), ExpectedRevision: 1, RequestKey: "correct-price"}
	adjusted, err := svc.SaveGarageExpense(sc, item.ID, last.Expense.ID, adjustment, usageTestNow)
	require.NoError(t, err)
	adjustment.RequestKey = "stale-price"
	_, err = svc.SaveGarageExpense(sc, item.ID, last.Expense.ID, adjustment, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	adjustment.Date, adjustment.ExpectedRevision, adjustment.RequestKey = dayBeforeEnergyClose, adjusted.Revision, "move-linked"
	_, err = svc.SaveGarageExpense(sc, item.ID, last.Expense.ID, adjustment, usageTestNow)
	require.ErrorIs(t, err, repo.ErrEnergyExpenseInUse)
	require.ErrorIs(t, svc.DeleteGarageExpense(sc, item.ID, last.Expense.ID,
		repo.ServiceCommand{ExpectedRevision: adjusted.Revision, RequestKey: "delete-linked"}, usageTestNow), repo.ErrEnergyExpenseInUse)
	require.Equal(t, "29.00", *read(false).Events[0].Expense.Amount)

	failed := partial
	failed.ExpectedRevision, failed.RequestKey, failed.Price, failed.ExpenseID = 1, "failed-relink", nil, &last.Expense.ID
	_, err = svc.SaveEnergy(sc, item.ID, middle.ID, failed, usageTestNow)
	require.Error(t, err)
	require.Equal(t, middle.Expense, read(false).Events[1].Expense)
	duplicate := closing
	duplicate.RequestKey = "duplicate-time"
	_, err = svc.SaveEnergy(sc, item.ID, uuid.Nil, duplicate, usageTestNow)
	require.ErrorIs(t, err, repo.ErrEnergyTimestamp)
	countExpense(3)

	lastInput.ReadingID = end.ID
	lastInput.Update.RawValue, lastInput.Update.Reason = "1330", "Odometer transcription"
	lastInput.Update.ExpectedRevision, lastInput.Update.RequestKey = end.Revision, "correction"
	_, err = svc.RecordReading(sc, lastInput, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "33", read(false).Trends[0].Intervals[0].MPGUS)

	remove := repo.EnergyRemoval{ExpectedRevision: middle.Revision, RequestKey: "remove-middle"}
	require.NoError(t, svc.RemoveEnergy(sc, item.ID, middle.ID, remove, usageTestNow))
	require.NoError(t, svc.RemoveEnergy(sc, item.ID, middle.ID, remove, usageTestNow))
	feed, err := f.repos.Garage.DetailActivity(sc, sc.GID, item.ID, "", 50)
	require.NoError(t, err)
	stops := 0
	for _, event := range feed.Events {
		require.NotEqual(t, middle.ID, event.RecordID)
		if event.RecordID == last.ID {
			stops++
			require.Equal(t, "fuel", event.Stream)
			require.Equal(t, "6", event.Quantity)
			require.Equal(t, last.Unit, event.Unit)
			require.Equal(t, last.Expense.ID, event.Expense.ID)
			require.Equal(t, "29.00", *event.Expense.Amount)
		}
	}
	require.Equal(t, 1, stops)
	encoded, err := json.Marshal(feed)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "Private fixture station")
	gaps := read(false).Trends[0].Intervals
	require.Len(t, gaps, 1)
	require.Equal(t, "missing_event", gaps[0].Gap)
	countExpense(3)

	// Two submissions can compete for the released expense and only one links it.
	partial.Price, partial.ExpenseID = nil, &middle.Expense.ID
	contenders := make(chan error, 2)
	for i := range 2 {
		in := partial
		in.At = in.At.Add(time.Duration(i+1) * time.Minute)
		in.RequestKey = uuid.NewString()
		go func() {
			_, err := svc.SaveEnergy(sc, item.ID, uuid.Nil, in, usageTestNow)
			contenders <- err
		}()
	}
	successes := 0
	for range 2 {
		err := <-contenders
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, repo.ErrEnergyExpenseInUse, err)
		}
	}
	require.Equal(t, 1, successes)
	require.Len(t, read(false).Events, 3)
	countExpense(3)
	ownership, err := svc.OwnershipCosts(sc, item.ID, repo.OwnershipFilter{Year: 2024, Category: garage.CostFuel}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, ownership.Events, 3)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "53.00"}}, ownership.Totals.Amounts)

	checkEnergyArchive(t, f, sc, item, first, last)
}

func TestEnergyMinorUnits(t *testing.T) {
	minor, err := energyMinorUnits("12.34567890", 8)
	require.NoError(t, err)
	require.EqualValues(t, 1234567890, minor)
	minor, err = energyMinorUnits("0", 0)
	require.NoError(t, err)
	require.Zero(t, minor)
	for _, invalid := range []string{"-1", "1.001", "1.", "1,2", "1000000000000.01"} {
		_, err := energyMinorUnits(invalid, 2)
		require.ErrorIs(t, err, garage.ErrEnergyInput, invalid)
	}
}

func checkEnergyArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, first, last repo.EnergyEventView) {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(sc, "Restore energy", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	restore := func(gid uuid.UUID, data []byte) repo.ExportOut {
		t.Helper()
		key := gid.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), data, nil))
		importJob, err := f.repos.Exports.CreateImport(sc, gid, key, int64(len(data)), "")
		require.NoError(t, err)
		f.svc.Exports.RunImport(sc, gid, sc.UID, importJob.ID)
		result, err := f.repos.Exports.Get(sc, gid, importJob.ID)
		require.NoError(t, err)
		return result
	}
	invalid := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name != "garage_energy_events.json" {
			return data
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(data, &rows))
		for _, row := range rows {
			if row["id"] == last.ID.String() {
				row["local_date"] = dayBeforeEnergyClose
			}
		}
		out, err := json.Marshal(rows)
		require.NoError(t, err)
		return out
	})
	require.Contains(t, restore(dst.ID, invalid).Error, "restore energy")
	result := restore(dst.ID, raw)
	require.Equal(t, "completed", result.Status, result.Error)
	dest := sc
	dest.GID = dst.ID
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(dest)
	require.NoError(t, err)
	page, err := f.svc.Garage.EnergyHistory(dest, restored.ID, garage.EnergyPeriod{Stream: garage.Fuel}, uuid.Nil, 30, true)
	require.NoError(t, err)
	require.Len(t, page.Events, 3)
	require.NotEqual(t, first.Expense.ID, page.Events[2].Expense.ID)
	originalExpense, err := f.svc.Garage.GarageExpense(sc, item.ID, first.Expense.ID)
	require.NoError(t, err)
	restoredExpense, err := f.svc.Garage.GarageExpense(dest, restored.ID, page.Events[2].Expense.ID)
	require.NoError(t, err)
	require.NotNil(t, originalExpense.ProjectID)
	require.NotNil(t, restoredExpense.ProjectID)
	require.NotEqual(t, *originalExpense.ProjectID, *restoredExpense.ProjectID)
	require.Equal(t, originalExpense.AmountMinor, restoredExpense.AmountMinor)
	require.NotEqual(t, *first.ReadingID, *page.Events[2].ReadingID)
	require.Equal(t, first.Station, page.Events[2].Station)
	require.True(t, page.CanWrite)
	require.Empty(t, page.Trends[0].Intervals[0].MPGUS)
	checkRestoredEnergyTimestamps(t, f, dest, restored.ID, last.At, page.Events[0].ID, len(page.Events))
	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(dest, dst.ID, restored.ID, true))
	require.False(t, f.client.GarageEnergyEvent.Query().Where(garageenergyevent.EntityIDEQ(restored.ID)).ExistX(dest))

	legacy := garageArchiveForVersion(t, raw, costArchiveVersion)
	prior, err := f.repos.Groups.GroupCreate(sc, "Restore prior expense archive", sc.UID)
	require.NoError(t, err)
	result = restore(prior.ID, legacy)
	require.Equal(t, "completed", result.Status, result.Error)
	require.Equal(t, 3, f.client.GarageExpense.Query().Where(garageexpense.GroupIDEQ(prior.ID)).CountX(sc))
}

func checkRestoredEnergyTimestamps(t *testing.T, f garageFixture, dest Context, itemID uuid.UUID, restoredAt time.Time, restoredID uuid.UUID, expenseCount int) {
	t.Helper()
	duplicate := testEnergyUpdate(6, "3", false, "restored-duplicate-time")
	duplicate.At = restoredAt
	_, err := f.svc.Garage.SaveEnergy(dest, itemID, uuid.Nil, duplicate, usageTestNow)
	require.ErrorIs(t, err, repo.ErrEnergyTimestamp)
	require.Equal(t, expenseCount, f.client.GarageExpense.Query().Where(garageexpense.EntityIDEQ(itemID)).CountX(dest))

	later := testEnergyUpdate(6, "3", false, "later-energy-stop")
	later.At = restoredAt.Add(time.Hour)
	added, err := f.svc.Garage.SaveEnergy(dest, itemID, uuid.Nil, later, usageTestNow)
	require.NoError(t, err)
	history, err := f.svc.Garage.EnergyHistory(dest, itemID, garage.EnergyPeriod{Stream: garage.Fuel}, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.Len(t, history.Events, 1)
	require.Equal(t, added.ID, history.Events[0].ID)
	require.NotNil(t, history.NextCursor)
	next, err := f.svc.Garage.EnergyHistory(dest, itemID, garage.EnergyPeriod{Stream: garage.Fuel}, *history.NextCursor, 1, false)
	require.NoError(t, err)
	require.Len(t, next.Events, 1)
	require.Equal(t, restoredID, next.Events[0].ID)
	require.Equal(t, next.Events[0].LocalDate, history.Events[0].LocalDate)
}
