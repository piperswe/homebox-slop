package services

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEnergyHistoryBoundsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			enableEnergyVehicle(t, f, sc, item.ID)
			seedOlderEnergyHistory(t, f, sc, item.ID)
			energy := f.svc.Garage
			light, err := energy.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{MeterSettings: repo.MeterSettings{
				Name: "Odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi",
			}, RequestKey: "light-meter"}, usageTestNow)
			require.NoError(t, err)
			first, err := energy.RecordReading(sc, testCounterReading(item.ID, light.ID, "2024-02-29", "1000", "mi", "first-mileage"), usageTestNow)
			require.NoError(t, err)
			last, err := energy.RecordReading(sc, testCounterReading(item.ID, light.ID, "2024-03-05", "1300", "mi", "last-mileage"), usageTestNow)
			require.NoError(t, err)

			open, partial, close := testEnergyUpdate(1, "8", true, "opening-full"), testEnergyUpdate(3, "4", false, "partial"), testEnergyUpdate(6, "6", true, "closing-full")
			open.ReadingID, close.ReadingID = &first.ID, &last.ID
			left, err := energy.SaveEnergy(sc, item.ID, uuid.Nil, open, usageTestNow)
			require.NoError(t, err)
			middle, err := energy.SaveEnergy(sc, item.ID, uuid.Nil, partial, usageTestNow)
			require.NoError(t, err)
			right, err := energy.SaveEnergy(sc, item.ID, uuid.Nil, close, usageTestNow)
			require.NoError(t, err)

			page, err := energy.EnergyHistory(sc, item.ID, garage.EnergyPeriod{}, uuid.Nil, 1, false)
			require.NoError(t, err)
			require.True(t, page.TrendLimited)
			require.Empty(t, page.Trends)
			require.Len(t, page.Events, 1)
			require.Equal(t, right.ID, page.Events[0].ID)
			require.Equal(t, right.ID, *page.NextCursor)
			next, err := energy.EnergyHistory(sc, item.ID, garage.EnergyPeriod{}, *page.NextCursor, 1, false)
			require.NoError(t, err)
			require.True(t, next.TrendLimited)
			require.Len(t, next.Events, 1)
			require.Equal(t, middle.ID, next.Events[0].ID)

			period := garage.EnergyPeriod{From: "2024-02-29", Through: "2024-03-05", Stream: garage.Fuel}
			bounded, err := energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 3, false)
			require.NoError(t, err)
			require.False(t, bounded.TrendLimited)
			require.Len(t, bounded.Events, 3)
			require.Nil(t, bounded.NextCursor)
			require.Equal(t, "30", bounded.Trends[0].Intervals[0].MPGUS)
			period.From = dayBeforeEnergyClose
			gap, err := energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 1, false)
			require.NoError(t, err)
			require.False(t, gap.TrendLimited)
			require.Len(t, gap.Events, 1)
			require.Equal(t, left.ID, gap.Trends[0].Intervals[0].StartID)
			require.Equal(t, right.ID, gap.Trends[0].Intervals[0].EndID)
			require.Equal(t, "period_boundary", gap.Trends[0].Intervals[0].Gap)
			_, err = energy.EnergyHistory(sc, item.ID, period, middle.ID, 1, false)
			require.True(t, ent.IsNotFound(err), err)
			period.Through = dayBeforeEnergyClose
			gap, err = energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 1, false)
			require.NoError(t, err)
			require.Empty(t, gap.Events)
			require.Equal(t, right.ID, gap.Trends[0].Intervals[0].EndID)

			checkEnergyChargePeriod(t, f, sc, item.ID)
			checkEnergyMeterAndSourceLimits(t, f, sc, item.ID, right)
		})
	}
}

func checkEnergyChargePeriod(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID) {
	t.Helper()
	record := func(day, target int) repo.EnergyEventView {
		t.Helper()
		update := testEnergyUpdate(day, "20", target == 100, "charge-"+strconv.Itoa(day))
		update.Stream, update.EnergyType, update.Unit, update.Basis = garage.Charging, "electricity", "kWh", garage.Wall
		if !update.Full {
			update.EndCharge = &target
		}
		out, err := f.svc.Garage.SaveEnergy(sc, itemID, uuid.Nil, update, usageTestNow)
		require.NoError(t, err)
		return out
	}
	record(1, 100)
	first := record(2, 80)
	record(3, 60)
	last := record(6, 80)
	record(9, 100)
	period := garage.EnergyPeriod{From: "2024-03-03", Through: dayBeforeEnergyClose, Stream: garage.Charging}
	out, err := f.svc.Garage.EnergyHistory(sc, itemID, period, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.False(t, out.TrendLimited)
	require.Empty(t, out.Events)
	require.Len(t, out.Trends, 1)
	require.Len(t, out.Trends[0].Intervals, 1)
	interval := out.Trends[0].Intervals[0]
	require.Equal(t, first.ID, interval.StartID)
	require.Equal(t, last.ID, interval.EndID)
	require.Equal(t, "period_boundary", interval.Gap)
	_, err = f.svc.Garage.EnergyHistory(sc, itemID, garage.EnergyPeriod{Stream: garage.Fuel}, first.ID, 1, false)
	require.True(t, ent.IsNotFound(err), err)

	// Fuel and charging can share one timestamp, so chronological cursors use the UUID as a tie-breaker.
	sameDay := garage.EnergyPeriod{From: last.LocalDate, Through: last.LocalDate}
	head, err := f.svc.Garage.EnergyHistory(sc, itemID, sameDay, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.Len(t, head.Events, 1)
	require.NotNil(t, head.NextCursor)
	tail, err := f.svc.Garage.EnergyHistory(sc, itemID, sameDay, *head.NextCursor, 1, false)
	require.NoError(t, err)
	require.Len(t, tail.Events, 1)
	require.True(t, head.Events[0].At.Equal(tail.Events[0].At))
	require.NotEqual(t, head.Events[0].Stream, tail.Events[0].Stream)
	require.Nil(t, tail.NextCursor)
}

func seedOlderEnergyHistory(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID) {
	t.Helper()
	const count = 1001
	day := time.Date(2023, 1, 1, 6, 0, 0, 0, time.UTC)
	for offset := 0; offset < count; offset += 100 {
		var expenses []*ent.GarageExpenseCreate
		for range min(100, count-offset) {
			expenses = append(expenses, f.client.GarageExpense.Create().SetGroupID(sc.GID).SetEntityID(itemID).
				SetDate("2023-01-01").SetCategory(string(garage.CostFuel)).SetKind(garage.ExpenseCharge).
				SetTitle("Imported fuel expense").SetCurrency("usd"))
		}
		saved, err := f.client.GarageExpense.CreateBulk(expenses...).Save(sc)
		require.NoError(t, err)
		var events []*ent.GarageEnergyEventCreate
		for i, expense := range saved {
			at := day.Add(time.Duration(offset+i) * time.Minute)
			events = append(events, f.client.GarageEnergyEvent.Create().SetEntityID(itemID).SetExpenseID(expense.ID).
				SetStream(garageenergyevent.StreamFuel).SetOccurredAt(at).SetLocalDate(expense.Date).
				SetLocalTime(at.Add(-6*time.Hour).Format("15:04")).SetEnergyType("gasoline").
				SetQuantity("4").SetUnit("gal_us").SetBasis(string(garage.Dispensed)).SetFull(offset+i == count-1))
		}
		require.NoError(t, f.client.GarageEnergyEvent.CreateBulk(events...).Exec(sc))
	}
}

func checkEnergyMeterAndSourceLimits(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, right repo.EnergyEventView) {
	t.Helper()
	energy := f.svc.Garage
	heavy, err := energy.SaveMeter(sc, itemID, uuid.Nil, repo.MeterUpdate{MeterSettings: repo.MeterSettings{
		Name: "Imported meter", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km",
	}, RequestKey: "heavy-meter"}, usageTestNow)
	require.NoError(t, err)
	initial, err := f.client.MeterSegment.Query().Where(metersegment.MeterIDEQ(heavy.ID)).Only(sc)
	require.NoError(t, err)
	const count = 4001
	const day = "2024-01-01"
	for offset := 0; offset < count; offset += 100 {
		var readings []*ent.UsageReadingCreate
		for i := range min(100, count-offset) {
			value := strconv.Itoa(offset + i + 1)
			readings = append(readings, f.client.UsageReading.Create().SetMeterID(heavy.ID).SetSegmentID(initial.ID).
				SetObservedDate(day).SetDayOrder(offset+i+1).SetRawValue(value).SetRawUnit("km").SetNormalizedValue(value).SetSource("fixture"))
		}
		require.NoError(t, f.client.UsageReading.CreateBulk(readings...).Exec(sc))
	}
	sources, err := energy.EnergySources(sc, itemID, garage.Fuel, time.Date(2024, 1, 1, 18, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.True(t, sources.Limited)
	require.Len(t, sources.Readings, 100)
	require.Equal(t, "1", sources.Readings[0].Quantity)
	require.Empty(t, sources.Expenses)
	linkedDay, err := energy.EnergySources(sc, itemID, garage.Fuel, right.At)
	require.NoError(t, err)
	require.Empty(t, linkedDay.Expenses)

	period := garage.EnergyPeriod{From: "2024-02-29", Through: "2024-03-05", Stream: garage.Fuel}
	bounded, err := energy.EnergyHistory(sc, itemID, period, uuid.Nil, 3, false)
	require.NoError(t, err)
	require.False(t, bounded.TrendLimited)
	require.Equal(t, "30", bounded.Trends[0].Intervals[0].MPGUS)

	// Restore-style fixture writes avoid replaying a large prefix for every import row.
	end, err := f.client.UsageReading.Create().SetMeterID(heavy.ID).SetSegmentID(initial.ID).
		SetObservedDate(right.LocalDate).SetDayOrder(1).SetRawValue("5000").SetRawUnit("km").
		SetNormalizedValue("5000").SetSource("fixture").Save(sc)
	require.NoError(t, err)
	require.NoError(t, f.client.GarageEnergyEvent.UpdateOneID(right.ID).SetReadingID(end.ID).Exec(sc))
	bounded, err = energy.EnergyHistory(sc, itemID, period, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.True(t, bounded.TrendLimited)
	require.Empty(t, bounded.Trends)
	require.Len(t, bounded.Events, 1)
	require.Equal(t, end.ID, *bounded.Events[0].ReadingID)

	period.Through = dayBeforeEnergyClose
	bounded, err = energy.EnergyHistory(sc, itemID, period, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.False(t, bounded.TrendLimited)
	require.Equal(t, "period_boundary", bounded.Trends[0].Intervals[0].Gap)
}
