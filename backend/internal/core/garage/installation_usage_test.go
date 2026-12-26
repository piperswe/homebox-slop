package garage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func mountRecord(at UsagePoint, value, unit string) UsageRecord {
	return UsageRecord{ID: uuid.New(), UsageObservation: UsageObservation{At: at, RawValue: value, Unit: unit}}
}

func mountMeter(t *testing.T, id uuid.UUID, dimension Dimension, mode MeterMode, records ...UsageRecord) MountMeter {
	t.Helper()
	history, err := ReplayUsage(dimension, mode, false, uuid.New(), records, installationToday)
	require.NoError(t, err)
	meter, err := NewMountMeter(id, records, history)
	require.NoError(t, err)
	return meter
}

func TestMountedUsageTransfersKeepPriorUnknownAndIndependentMeasures(t *testing.T) {
	fork, firstBike, secondBike := uuid.New(), uuid.New(), uuid.New()
	firstHours, secondHours, firstDistance := uuid.New(), uuid.New(), uuid.New()
	firstStart, secondStart := mountPoint("01", "", 50), mountPoint("07", "", 100)
	secondEnd := mountPoint("11", "", 150)
	a := mountRecord(mountPoint("01", "", 2), "120", "h")
	b := mountRecord(mountPoint("07", "", 9), "150", "h")
	c := mountRecord(mountPoint("07", "", 1), "18", "h")
	d := mountRecord(mountPoint("11", "", 1), "30", "h")
	e := mountRecord(mountPoint("01", "", 33), "10", "mi")
	f := mountRecord(mountPoint("07", "", 10), "15", "mi")
	installed := []Installation{
		{ID: uuid.New(), PartID: fork, HostID: firstBike, Start: firstStart, End: &secondStart,
			StartReadings: map[uuid.UUID]uuid.UUID{firstHours: a.ID, firstDistance: e.ID},
			EndReadings:   map[uuid.UUID]uuid.UUID{firstHours: b.ID, firstDistance: f.ID}, Observed: true, Revision: 1},
		{ID: uuid.New(), PartID: fork, HostID: secondBike, Start: secondStart, End: &secondEnd,
			StartReadings: map[uuid.UUID]uuid.UUID{secondHours: c.ID}, EndReadings: map[uuid.UUID]uuid.UUID{secondHours: d.ID}, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(installed, installationToday))
	meters := map[uuid.UUID]MountMeter{
		firstBike:  mountMeter(t, firstHours, Duration, Counter, a, b),
		secondBike: mountMeter(t, secondHours, Duration, Counter, c, d),
	}
	require.Equal(t, MountedUsage{Known: "42", Gaps: MountUnknownStart}, CalculateMountedUsage(fork, installed, meters, secondEnd))
	distance := map[uuid.UUID]MountMeter{firstBike: mountMeter(t, firstDistance, Distance, Counter, e, f)}
	require.Equal(t, MountUnknownStart|MountNoMeter,
		CalculateMountedUsage(fork, installed, distance, secondEnd).Gaps)
	got := CalculateMountedUsage(fork, installed, distance, secondStart)
	shown, err := DisplayQuantity(got.Known, "mi", Distance)
	require.NoError(t, err)
	require.Equal(t, "5", shown)
	installed[0].EndReadings = nil
	got = CalculateMountedUsage(fork, installed, meters, secondEnd)
	require.Equal(t, "12", got.Known)
	require.NotZero(t, got.Gaps&MountMissingLastReading)
}

func TestMountedUsageNestedClippingAndIncompleteCounter(t *testing.T) {
	hub, wheel, bike := uuid.New(), uuid.New(), uuid.New()
	meterID := uuid.New()
	start, finish := mountPoint("05", "", 1), mountPoint("15", "", 1)
	a := mountRecord(mountPoint("04", "", 1), "80", "km")
	b := mountRecord(mountPoint("05", "", 1), "90", "km")
	c := mountRecord(mountPoint("08", "", 1), "95", "km")
	d := mountRecord(mountPoint("09", "", 1), "1", "km")
	d.Transition = &CounterTransition{Kind: Replacement, Unit: "km"}
	e := mountRecord(mountPoint("15", "", 1), "7", "km")
	f := mountRecord(mountPoint("16", "", 1), "17", "km")
	installed := []Installation{
		{ID: uuid.New(), PartID: hub, HostID: wheel, Start: start, StartReadings: map[uuid.UUID]uuid.UUID{meterID: b.ID}, Revision: 1},
		{ID: uuid.New(), PartID: wheel, HostID: bike, Start: start, End: &finish,
			EndReadings: map[uuid.UUID]uuid.UUID{meterID: e.ID}, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(installed, installationToday))
	meters := map[uuid.UUID]MountMeter{bike: mountMeter(t, meterID, Distance, Counter, a, b, c, d, e, f)}
	got := CalculateMountedUsage(hub, installed, meters, mountPoint("16", "", 1))
	require.Equal(t, MountedUsage{Known: "11", Gaps: MountCounterDiscontinuity | MountNoMeter}, got)
}

func TestMountedUsageCountsOnlyContainedTrips(t *testing.T) {
	chain, bike := uuid.New(), uuid.New()
	meterID := uuid.New()
	start, end := mountPoint("10", "10:00", 1), mountPoint("10", "15:00", 2)
	trip := func(from, to, duration string, order int) UsageRecord {
		record := mountRecord(mountPoint("10", to, order+1), duration, "min")
		begin := mountPoint("10", from, order)
		record.TripStart = &begin
		return record
	}
	meters := map[uuid.UUID]MountMeter{bike: mountMeter(t, meterID, Duration, Trips,
		trip("09:00", "11:00", "120", 10), trip("11:00", "12:00", "60", 12),
		trip("13:00", "14:00", "60", 14), trip("14:00", "16:00", "120", 16))}
	installed := []Installation{{ID: uuid.New(), PartID: chain, HostID: bike, Start: start, End: &end, Revision: 1}}
	got := CalculateMountedUsage(chain, installed, meters, end)
	require.Equal(t, MountedUsage{Known: "2", Gaps: MountUnobservedPeriod | MountMissingFirstReading | MountMissingLastReading}, got)
}
