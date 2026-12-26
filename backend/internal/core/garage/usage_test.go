package garage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const testToday = "2026-12-26"

func at(date string, order int) UsagePoint { return UsagePoint{Date: date, Order: order} }

func observation(date string, order int, raw, unit string) UsageRecord {
	return UsageRecord{ID: uuid.New(), UsageObservation: UsageObservation{At: at(date, order), RawValue: raw, Unit: unit}}
}

func TestUsageQuantityPreservesExactInput(t *testing.T) {
	for _, tc := range []struct {
		dimension         Dimension
		unit, raw, exact  string
		displayUnit, want string
	}{
		{Distance, "mi", "10000", "402336/25", "km", "16093.44"},
		{Distance, "km", "16093.44", "402336/25", "mi", "10000"},
		{Volume, "gal_us", "0.123456", "912757416417/1953125000000", "gal_us", "0.123456"},
		{Duration, "min", "1", "1/60", "min", "1"},
		{Cycles, "cycles", "00017", "17", "cycles", "17"},
	} {
		t.Run(string(tc.dimension)+"/"+tc.unit, func(t *testing.T) {
			exact, err := NormalizeQuantity(tc.raw, tc.unit, tc.dimension)
			require.NoError(t, err)
			require.Equal(t, tc.exact, exact)
			display, err := DisplayQuantity(exact, tc.displayUnit, tc.dimension)
			require.NoError(t, err)
			require.Equal(t, tc.want, display)
		})
	}
	for _, input := range []string{"-1", "1e3", "NaN", "1/2", "1234567890123", "1.1234567"} {
		_, err := NormalizeQuantity(input, "mi", Distance)
		require.ErrorIs(t, err, ErrUsageInput)
	}
	_, err := NormalizeQuantity("1.5", "cycles", Cycles)
	require.ErrorIs(t, err, ErrUsageInput)
	_, err = NormalizeQuantity("1", "L", Distance)
	require.ErrorIs(t, err, ErrUsageInput)
}

func TestUsageCounterBackfillAndSameDayOrder(t *testing.T) {
	first := observation("2024-02-28", 1, "10000", "mi")
	last := observation("2024-02-29", 3, "10010", "mi")
	last.At.Time = "16:00"
	mid := observation("2024-02-29", 1, "16098", "km")
	mid.At.Time = "08:00"
	segment := uuid.New()

	valid, err := ReplayUsage(Distance, Counter, true, segment, []UsageRecord{last, first, mid}, testToday)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{first.ID, mid.ID, last.ID}, []uuid.UUID{
		valid.Samples[0].ID, valid.Samples[1].ID, valid.Samples[2].ID,
	})
	require.Equal(t, segment, valid.Samples[2].Segment)
	require.True(t, valid.Samples[2].Lifetime)

	for _, change := range []struct {
		name string
		edit func(*UsageRecord)
	}{
		{"below earlier reading", func(reading *UsageRecord) { reading.RawValue = "16000" }},
		{"above later reading", func(reading *UsageRecord) { reading.RawValue = "16500" }},
		{"duplicate chronology", func(reading *UsageRecord) { reading.At.Order = 3 }},
		{"time contradicts order", func(reading *UsageRecord) { reading.At.Time = "17:00" }},
		{"malformed day", func(reading *UsageRecord) { reading.At.Date = "2023-02-29" }},
		{"future day", func(reading *UsageRecord) { reading.At.Date = "2026-12-27" }},
	} {
		t.Run(change.name, func(t *testing.T) {
			invalid := mid
			change.edit(&invalid)
			_, err := ReplayUsage(Distance, Counter, true, segment, []UsageRecord{last, first, invalid}, testToday)
			require.ErrorIs(t, err, ErrUsageInput)
		})
	}
}

func TestUsageRolloverAndReplacement(t *testing.T) {
	first := observation("2026-01-01", 1, "99980", "mi")
	rolled := observation("2026-01-02", 1, "00025", "mi")
	rolled.Transition = &CounterTransition{Kind: Rollover, Capacity: "100000", Unit: "mi"}
	replaced := observation("2026-01-03", 1, "40", "mi")
	replaced.Transition = &CounterTransition{Kind: Replacement, PriorFinal: "35", NewStart: "38", Unit: "mi"}
	later := observation("2026-01-04", 1, "41", "mi")

	for _, tc := range []struct {
		name           string
		priorKnown     bool
		finalValue     string
		mileage        []string
		wantLifetime   bool
		wantContinuity int
	}{
		{"known lifetime", true, "35", []string{"99980", "100025", "100037", "100038"}, true, 0},
		{"prior rollovers unknown", false, "35", []string{"0", "45", "57", "58"}, false, 0},
		{"replacement gap", true, "", []string{"99980", "100025", "100027", "100028"}, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transition := *replaced.Transition
			transition.PriorFinal = tc.finalValue
			replaced.Transition = &transition
			replayed, err := ReplayUsage(Distance, Counter, tc.priorKnown, uuid.New(),
				[]UsageRecord{later, replaced, first, rolled}, testToday)
			require.NoError(t, err)
			for i, sample := range replayed.Samples {
				display, err := DisplayQuantity(sample.Known, "mi", Distance)
				require.NoError(t, err)
				require.Equal(t, tc.mileage[i], display)
			}
			require.Equal(t, replaced.ID, replayed.Samples[3].Segment)
			require.Equal(t, tc.wantLifetime, replayed.Samples[3].Lifetime)
			require.Equal(t, tc.wantContinuity, replayed.Samples[3].Continuity)
		})
	}

	rolled.Transition.Capacity = "99980"
	_, err := ReplayUsage(Distance, Counter, true, uuid.New(), []UsageRecord{first, rolled}, testToday)
	require.ErrorIs(t, err, ErrUsageInput)
}

func TestUsageTripsRejectOverlapAndAllowTouchingPeriods(t *testing.T) {
	first := observation("2026-11-01", 2, "0.5", "h")
	firstStart := at("2026-11-01", 1)
	first.TripStart = &firstStart
	second := observation("2026-11-01", 3, "45", "min")
	secondStart := at("2026-11-01", 2)
	second.TripStart = &secondStart
	segment := uuid.New()
	replayed, err := ReplayUsage(Duration, Trips, false, segment, []UsageRecord{second, first}, testToday)
	require.NoError(t, err)
	require.Equal(t, "5/4", replayed.Samples[1].Known)
	require.False(t, replayed.Samples[1].Lifetime)
	secondStart.Order = 1
	_, err = ReplayUsage(Duration, Trips, false, segment, []UsageRecord{second, first}, testToday)
	require.ErrorIs(t, err, ErrUsageInput)
	secondStart.Order = 2
	first.At.Time, secondStart.Time = "08:00", "08:10"
	_, err = ReplayUsage(Duration, Trips, false, segment, []UsageRecord{second, first}, testToday)
	require.ErrorIs(t, err, ErrUsageInput)
}

func TestUsageForecastUsesLatestContinuousWindow(t *testing.T) {
	first := observation("2023-01-01", 1, "1", "h")
	baseline := observation("2024-01-30", 1, "10", "h")
	latest := observation("2024-02-29", 1, "40", "h")
	history, err := ReplayUsage(Duration, Counter, true, uuid.New(), []UsageRecord{first, baseline, latest}, testToday)
	require.NoError(t, err)
	forecast, err := history.Forecast("2024-03-30", "h", Duration, "")
	require.NoError(t, err)
	require.Equal(t, &UsageForecast{
		Basis: "confirmed_history", AnnualUse: "365", EstimatedKnown: "70", Unit: "h",
		BaselineDate: "2024-01-30", AsOf: "2024-03-30",
	}, forecast)
	require.False(t, history.Stale("2024-05-28"))
	require.True(t, history.Stale("2024-05-29"))
	require.Equal(t, "40", history.Samples[2].Known)

	latest.Transition = &CounterTransition{Kind: Replacement, Unit: "h"}
	gap, err := ReplayUsage(Duration, Counter, true, uuid.New(), []UsageRecord{first, baseline, latest}, testToday)
	require.NoError(t, err)
	forecast, err = gap.Forecast("2024-03-30", "h", Duration, "")
	require.NoError(t, err)
	require.Nil(t, forecast)
	forecast, err = gap.Forecast("2024-03-30", "h", Duration, "73")
	require.NoError(t, err)
	require.Equal(t, "16", forecast.EstimatedKnown)
	require.Equal(t, "annual_override", forecast.Basis)
}
