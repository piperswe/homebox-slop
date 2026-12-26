package garage

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNormalizeEnergy(t *testing.T) {
	for _, tc := range []struct{ value, unit, want string }{
		{"1", usGallonUnit, "473176473/125000000"},
		{"1", "gal_imp", "454609/100000"},
		{"0.100001", "L", "100001/1000000"},
	} {
		t.Run(tc.unit, func(t *testing.T) {
			m := EnergyMeasurement{Stream: Fuel, EnergyType: "gasoline", Basis: Dispensed, Quantity: tc.value, Unit: tc.unit}
			got, err := m.Normalize()
			require.NoError(t, err)
			require.Equal(t, tc.want, got.RatString())
			m.Quantity = "0"
			_, err = m.Normalize()
			require.ErrorIs(t, err, ErrEnergyInput)
		})
	}
	m := EnergyMeasurement{Stream: Charging, EnergyType: "electricity", Basis: Wall, Quantity: "0.000001", Unit: "kWh"}
	got, err := m.Normalize()
	require.NoError(t, err)
	require.Equal(t, "1/1000000", got.RatString())
	m.Unit = usGallonUnit
	_, err = m.Normalize()
	require.ErrorIs(t, err, ErrEnergyInput)
}

func energyFixture(t *testing.T, stream EnergyStream, day int, miles, quantity string, full bool, price *int64) EnergyObservation {
	t.Helper()
	at := time.Date(2024, time.February, day, 21, 0, 0, 0, time.UTC)
	calendar := at.Format(time.DateOnly)
	out := EnergyObservation{
		ID: uuid.New(), At: at, Day: calendar, Price: EnergyPrice{Currency: "USD", Minor: price, Exponent: 2},
		EnergyMeasurement: EnergyMeasurement{Stream: stream, Quantity: quantity, Full: full},
	}
	if miles != "" {
		km, err := NormalizeQuantity(miles, "mi", Distance)
		require.NoError(t, err)
		out.Reading = &EnergyReading{KnownKM: km, At: UsagePoint{Date: calendar, Order: 1}}
	}
	if stream == Fuel {
		out.EnergyType, out.Basis, out.Unit = "gasoline", Dispensed, usGallonUnit
	} else {
		out.EnergyType, out.Basis, out.Unit = "electricity", Wall, "kWh"
	}
	return out
}

func TestEnergyFuelFullToFull(t *testing.T) {
	opening := energyFixture(t, Fuel, 25, "1000", "8", true, new(int64(2400)))
	partial := energyFixture(t, Fuel, 27, "1125", "4", false, new(int64(0)))
	closing := energyFixture(t, Fuel, 29, "1300", "6", true, new(int64(1800)))
	observations := []EnergyObservation{closing, opening, partial}
	want := EnergyInterval{
		StartID: opening.ID, EndID: closing.ID, StartDay: opening.Day, EndDay: closing.Day,
		DistanceKM: "482.8032", DistanceMi: "300", Liters: "37.85411784",
		MPGUS: "30", MPGImperial: "36.02849777", LitersPer100KM: "7.84048611",
		Costs: []EnergyCost{{Currency: "USD", Total: "18", PerMile: "0.06", PerKM: "0.03728227"}},
	}
	trends, err := EnergyTrends(observations, EnergyPeriod{Stream: Fuel})
	require.NoError(t, err)
	require.Equal(t, []EnergyInterval{want}, trends[0].Intervals)
	require.Equal(t, []EnergyCost{{Currency: "USD", Total: "42"}}, trends[0].Costs)
	// A liter input cannot exceed entry precision.
	observations[2].Quantity, observations[2].Unit = "15.141647136", "L"
	// A quantity with nine fractional digits exceeds the accepted entry precision.
	_, err = EnergyTrends(observations, EnergyPeriod{})
	require.ErrorIs(t, err, ErrEnergyInput)
	// The normalized reading is independent of the source and display units.
	closingKM, err := NormalizeQuantity("2092.1472", "km", Distance)
	require.NoError(t, err)
	observations = []EnergyObservation{opening, partial, closing}
	observations[2].Reading.KnownKM = closingKM
	trends, err = EnergyTrends(observations, EnergyPeriod{})
	require.NoError(t, err)
	require.Equal(t, want, trends[0].Intervals[0])
}

func TestEnergyTrendGapsAndCorrections(t *testing.T) {
	for _, tc := range []struct {
		change func([]EnergyObservation)
		gap    string
	}{
		{func(r []EnergyObservation) { r[1].GapBefore = true }, "missing_event"},
		{func(r []EnergyObservation) { r[1].Removed = true }, "missing_event"},
		{func(r []EnergyObservation) { r[2].Reading = nil }, "missing_reading"},
		{func(r []EnergyObservation) { r[2].Reading.Continuity++ }, "meter_gap"},
		{func(r []EnergyObservation) { r[2].Reading.KnownKM = r[0].Reading.KnownKM }, "missing_distance"},
	} {
		t.Run(tc.gap, func(t *testing.T) {
			opening := energyFixture(t, Fuel, 25, "1000", "8", true, nil)
			partial := energyFixture(t, Fuel, 27, "1125", "4", false, nil)
			closing := energyFixture(t, Fuel, 29, "1300", "6", true, nil)
			rows := []EnergyObservation{opening, partial, closing}
			tc.change(rows)
			trends, err := EnergyTrends(rows, EnergyPeriod{Stream: Fuel})
			require.NoError(t, err)
			require.Equal(t, tc.gap, trends[0].Intervals[0].Gap)
			for _, row := range trends[0].Intervals {
				require.Empty(t, row.MPGUS)
			}
		})
	}
}

func TestEnergyChargingEquivalentBoundariesAndBasis(t *testing.T) {
	charge := func(day, miles, pct int, basis EnergyBasis, price *int64) EnergyObservation {
		row := energyFixture(t, Charging, day, fmt.Sprint(miles), "5", pct == 100, price)
		row.Basis, row.EndCharge = basis, &pct
		return row
	}
	observations := []EnergyObservation{
		charge(23, 100, 80, Battery, nil),
		charge(24, 125, 50, Wall, new(int64(100))),
		charge(25, 150, 80, Wall, new(int64(200))),
		charge(26, 175, 80, Battery, nil),
		charge(27, 200, 80, Wall, new(int64(100))),
		charge(28, 225, 80, Battery, new(int64(100))),
	}
	observations[5].Price = EnergyPrice{Currency: "EUR", Minor: new(int64(12345)), Exponent: 3}
	trends, err := EnergyTrends(observations, EnergyPeriod{})
	require.NoError(t, err)
	require.Empty(t, trends[0].Intervals)
	intervals := trends[1].Intervals
	require.Len(t, intervals, 4)
	require.Equal(t, "10", intervals[0].KWh)
	require.Equal(t, "20", intervals[0].KWhPer100Mi)
	require.Equal(t, Wall, intervals[0].Basis)
	require.True(t, intervals[0].UsageEstimated)
	require.Equal(t, "0.06", intervals[0].Costs[0].PerMile)
	require.Equal(t, "20", intervals[1].KWhPer100Mi)
	require.Equal(t, 1, intervals[1].MissingPriceCount)
	require.Empty(t, intervals[1].Costs)
	require.Equal(t, Battery, intervals[3].Basis)
	require.Equal(t, EnergyCost{Currency: "EUR", Total: "12.345", PerKM: "0.30683309", PerMile: "0.4938"}, intervals[3].Costs[0])
	require.Equal(t, []EnergyCost{{Currency: "EUR", Total: "12.345"}, {Currency: "USD", Total: "4"}}, trends[1].Costs)

	filtered, err := EnergyTrends(observations, EnergyPeriod{Stream: Charging, From: "2024-02-24", Through: "2024-02-25"})
	require.NoError(t, err)
	require.Equal(t, "period_boundary", filtered[0].Intervals[0].Gap)
	require.Empty(t, filtered[0].Intervals[0].KWh)
	require.Equal(t, []EnergyCost{{Currency: "USD", Total: "3"}}, filtered[0].Costs)

	observations[1].Basis = Battery
	trends, err = EnergyTrends(observations, EnergyPeriod{Stream: Charging})
	require.NoError(t, err)
	require.Equal(t, "mixed_measurement", trends[0].Intervals[0].Gap)
	require.Empty(t, trends[0].Intervals[0].KWh)
	require.Equal(t, "0.06", trends[0].Intervals[0].Costs[0].PerMile)
}

func TestEnergyRecurringPartialChargeTarget(t *testing.T) {
	opening := energyFixture(t, Charging, 25, "1000", "15", true, nil)
	partial := energyFixture(t, Charging, 26, "1025", "5", false, nil)
	next := energyFixture(t, Charging, 27, "1075", "10", false, nil)
	partial.EndCharge, next.EndCharge = new(80), new(80)
	trends, err := EnergyTrends([]EnergyObservation{opening, partial, next}, EnergyPeriod{Stream: Charging})
	require.NoError(t, err)
	require.Len(t, trends[0].Intervals, 2)
	require.Equal(t, "unequal_charge", trends[0].Intervals[0].Gap)
	require.Equal(t, "20", trends[0].Intervals[1].KWhPer100Mi)
	require.Equal(t, partial.ID, trends[0].Intervals[1].StartID)
	filtered, err := EnergyTrends([]EnergyObservation{opening, partial, next}, EnergyPeriod{Stream: Charging, Through: partial.Day})
	require.NoError(t, err)
	require.Len(t, filtered[0].Intervals, 2)
	require.Equal(t, "period_boundary", filtered[0].Intervals[1].Gap)
	require.Empty(t, filtered[0].Intervals[1].KWhPer100Mi)
}
