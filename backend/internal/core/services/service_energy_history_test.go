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
			seedLongEnergyHistory(t, f, sc, item.ID, garage.Fuel)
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
			require.Len(t, page.Trends, 1)
			require.Equal(t, garage.Charging, page.Trends[0].Stream)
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
			checkLongPartialChargeHistory(t, f, sc)
			checkAlternatingChargeHistory(t, f, sc)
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

func checkLongPartialChargeHistory(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	item := createEnergyHistoryVehicle(t, f, sc, "Daily charge vehicle")
	seedLongEnergyHistory(t, f, sc, item.ID, garage.Charging, 80)

	energy := f.svc.Garage
	fuel := testEnergyUpdate(3, "4", false, "mixed-stream-fuel")
	fuel.Price = &repo.EnergyPriceInput{Amount: new("3.50")}
	_, err := energy.SaveEnergy(sc, item.ID, uuid.Nil, fuel, usageTestNow)
	require.NoError(t, err)
	all, err := energy.EnergyHistory(sc, item.ID, garage.EnergyPeriod{}, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.True(t, all.TrendLimited)
	require.Len(t, all.Trends, 1)
	require.Equal(t, "3.5", all.Trends[0].Costs[0].Total)

	period := garage.EnergyPeriod{From: "2023-08-01", Through: "2023-08-07", Stream: garage.Charging}
	week, err := energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 10, false)
	require.NoError(t, err)
	require.False(t, week.TrendLimited)
	require.Len(t, week.Events, 7)
	require.Len(t, week.Trends, 1)
	require.Equal(t, []garage.EnergyCost{{Currency: "USD", Total: "7"}}, week.Trends[0].Costs)
	require.Len(t, week.Trends[0].Intervals, 8)
	require.Equal(t, "period_boundary", week.Trends[0].Intervals[0].Gap)
	require.Equal(t, "missing_reading", week.Trends[0].Intervals[1].Gap)
	require.Equal(t, "period_boundary", week.Trends[0].Intervals[7].Gap)

	period.From, period.Through = "2021-02-01", "2021-02-02"
	earlier, err := energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 10, false)
	require.NoError(t, err)
	require.False(t, earlier.TrendLimited)
	require.Len(t, earlier.Events, 2)
	require.Equal(t, "2", earlier.Trends[0].Costs[0].Total)
}

func createEnergyHistoryVehicle(t *testing.T, f garageFixture, sc Context, name string) repo.EntityOut {
	t.Helper()
	kind, err := f.repos.EntityTypes.GetDefault(sc, sc.GID, false)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: 1, EntityTypeID: kind.ID})
	require.NoError(t, err)
	enableEnergyVehicle(t, f, sc, item.ID)
	return item
}

func checkAlternatingChargeHistory(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	item := createEnergyHistoryVehicle(t, f, sc, "Alternating charge targets")
	seedLongEnergyHistory(t, f, sc, item.ID, garage.Charging, 80, 60)
	energy := f.svc.Garage
	meter, err := energy.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{MeterSettings: repo.MeterSettings{
		Name: "Alternating charge odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi",
	}, RequestKey: "alternating-charge-meter"}, usageTestNow)
	require.NoError(t, err)
	day := func(index int) string {
		return time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, index).Format(time.DateOnly)
	}
	for _, start := range []int{67, 986} {
		period := garage.EnergyPeriod{From: day(start), Through: day(start + 14), Stream: garage.Charging}
		for i := start; i < start+15; i++ {
			row, err := energy.RecordReading(sc, testCounterReading(item.ID, meter.ID, day(i), strconv.Itoa(i*20), "mi", uuid.NewString()), usageTestNow)
			require.NoError(t, err)
			require.NoError(t, f.client.GarageEnergyEvent.Update().Where(garageenergyevent.EntityIDEQ(item.ID),
				garageenergyevent.LocalDateEQ(day(i))).SetReadingID(row.ID).Exec(sc))
		}
		page, err := energy.EnergyHistory(sc, item.ID, period, uuid.Nil, 30, false)
		require.NoError(t, err)
		require.False(t, page.TrendLimited)
		require.Len(t, page.Events, 15)
		require.Len(t, page.Trends, 1)
		trend := page.Trends[0]
		require.Equal(t, start > 67, trend.ContextEstimated)
		require.Equal(t, []garage.EnergyCost{{Currency: "USD", Total: "15"}}, trend.Costs)
		valid := 0
		for _, interval := range trend.Intervals {
			if interval.Gap == "" {
				require.Equal(t, "20", interval.KWhPer100Mi)
				valid++
			}
		}
		require.GreaterOrEqual(t, valid, 6)
	}
}

func seedLongEnergyHistory(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, stream garage.EnergyStream, targets ...int) {
	t.Helper()
	const count = 1001
	day, step := time.Date(2023, 1, 1, 6, 0, 0, 0, time.UTC), time.Minute
	category, energyType, unit, basis := garage.CostFuel, "gasoline", "gal_us", garage.Dispensed
	if stream == garage.Charging {
		day, step = time.Date(2021, 1, 1, 18, 0, 0, 0, time.UTC), 24*time.Hour
		category, energyType, unit, basis = garage.CostCharging, "electricity", "kWh", garage.Wall
	}
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	for offset := 0; offset < count; offset += 100 {
		var expenses []*ent.GarageExpenseCreate
		for i := range min(100, count-offset) {
			at := day.Add(time.Duration(offset+i) * step)
			expenses = append(expenses, f.client.GarageExpense.Create().SetGroupID(sc.GID).SetEntityID(itemID).
				SetDate(at.In(zone).Format(time.DateOnly)).SetCategory(string(category)).SetKind(garage.ExpenseCharge).
				SetTitle("Imported energy expense").SetCurrency("usd").SetCollectionCurrency("usd").
				SetCurrencyExponent(2).SetAmountMinor(100))
		}
		saved, err := f.client.GarageExpense.CreateBulk(expenses...).Save(sc)
		require.NoError(t, err)
		var events []*ent.GarageEnergyEventCreate
		for i, expense := range saved {
			at := day.Add(time.Duration(offset+i) * step)
			event := f.client.GarageEnergyEvent.Create().SetEntityID(itemID).SetExpenseID(expense.ID).
				SetStream(garageenergyevent.Stream(stream)).SetOccurredAt(at).SetLocalDate(expense.Date).
				SetLocalTime(at.In(zone).Format("15:04")).SetEnergyType(energyType).
				SetQuantity("4").SetUnit(unit).SetBasis(string(basis))
			if stream == garage.Charging {
				event.SetEndCharge(targets[(offset+i)%len(targets)])
			} else {
				event.SetFull(offset+i == count-1)
			}
			events = append(events, event)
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
	require.Len(t, bounded.Trends, 1)
	require.Empty(t, bounded.Trends[0].Intervals)
	require.Equal(t, 3, bounded.Trends[0].MissingPriceCount)
	require.Len(t, bounded.Events, 1)
	require.Equal(t, end.ID, *bounded.Events[0].ReadingID)

	period.Through = dayBeforeEnergyClose
	bounded, err = energy.EnergyHistory(sc, itemID, period, uuid.Nil, 1, false)
	require.NoError(t, err)
	require.False(t, bounded.TrendLimited)
	require.Equal(t, "period_boundary", bounded.Trends[0].Intervals[0].Gap)
}
