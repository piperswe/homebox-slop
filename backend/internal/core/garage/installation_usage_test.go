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
	got := CalculateMountedUsage(fork, installed, meters, secondEnd)
	require.Equal(t, "42", got.Known)
	require.Equal(t, MountUnknownStart, got.Gaps)
	distance := map[uuid.UUID]MountMeter{firstBike: mountMeter(t, firstDistance, Distance, Counter, e, f)}
	require.Equal(t, MountUnknownStart|MountNoMeter,
		CalculateMountedUsage(fork, installed, distance, secondEnd).Gaps)
	got = CalculateMountedUsage(fork, installed, distance, secondStart)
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
	require.Equal(t, "11", got.Known)
	require.Equal(t, MountCounterDiscontinuity|MountNoMeter, got.Gaps)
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
	require.Equal(t, "2", got.Known)
	require.Equal(t, MountUnobservedPeriod|MountMissingFirstReading|MountMissingLastReading, got.Gaps)
}

func TestMountedUsageAsOfDateAndPassiveStorage(t *testing.T) {
	tire, wheel, bike := uuid.New(), uuid.New(), uuid.New()
	bikeMeter, wheelMeter := uuid.New(), uuid.New()
	firstStart, firstEnd, secondStart := mountPoint("01", "", 1), mountPoint("03", "", 1), mountPoint("20", "", 1)
	a := mountRecord(firstStart, "10000", "mi")
	b := mountRecord(firstEnd, "13000", "mi")
	c := mountRecord(secondStart, "20000", "mi")
	d := mountRecord(mountPoint("21", "", 1), "21000", "mi")
	e := mountRecord(mountPoint("21", "15:00", 2), "22000", "mi")
	timeline := []Installation{
		{ID: uuid.New(), PartID: tire, HostID: wheel, Start: firstStart, Revision: 1},
		{ID: uuid.New(), PartID: wheel, HostID: bike, Start: firstStart, End: &firstEnd, Revision: 1,
			StartReadings: map[uuid.UUID]uuid.UUID{bikeMeter: a.ID}, EndReadings: map[uuid.UUID]uuid.UUID{bikeMeter: b.ID}},
		{ID: uuid.New(), PartID: wheel, HostID: bike, Start: secondStart, Revision: 1, StartReadings: map[uuid.UUID]uuid.UUID{bikeMeter: c.ID}},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	meters := map[uuid.UUID]MountMeter{
		bike:  mountMeter(t, bikeMeter, Distance, Counter, a, b, c, d, e),
		wheel: mountMeter(t, wheelMeter, Distance, Counter, mountRecord(firstStart, "10", "mi")),
	}
	options := MountedUsageOptions{Dimension: Distance, PassiveHosts: map[uuid.UUID]bool{wheel: true}}
	through := mountPoint("21", "12:00", 1_000_000)
	got := CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	requireMountedMiles(t, "4000", got)
	require.Empty(t, got.GapPeriods)
	require.Equal(t, []MountedUsageStoragePeriod{{Start: firstEnd, End: secondStart}}, got.StoredPeriods)
	ordinary := CalculateMountedUsage(tire, timeline, meters, through)
	requireMountedMiles(t, "4000", ordinary)
	require.NotZero(t, ordinary.Gaps&MountMissingFirstReading)
	completed := CalculateMountedUsageWithOptions(tire, timeline, meters, mountPoint("21", "16:00", 1_000_000), options)
	requireMountedMiles(t, "5000", completed)

	// A physical removal with an unknown relative order still needs evidence.
	end := mountPoint("21", "12:00", 1)
	timeline[2].End = &end
	closed := CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	requireMountedMiles(t, "3000", closed)
	require.NotZero(t, closed.Gaps&MountMissingLastReading)
	timeline[2].End = nil
	timeline[2].Observed = true
	uncertainRefit := CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	requireMountedMiles(t, "4000", uncertainRefit)
	require.Equal(t, []MountedUsageGapPeriod{{Start: &firstEnd, End: secondStart, Gap: MountUnknownStart}}, uncertainRefit.GapPeriods)
	require.Empty(t, uncertainRefit.StoredPeriods)
	nestedEnd := mountPoint("10", "", 1)
	timeline[0].End = &nestedEnd
	beforeObservation := CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	requireMountedMiles(t, "3000", beforeObservation)
	require.Equal(t, []MountedUsageGapPeriod{{Start: &firstEnd, End: nestedEnd, Gap: MountUnknownStart}}, beforeObservation.GapPeriods)
	require.Empty(t, beforeObservation.StoredPeriods)
	timeline[0].End = nil
	timeline[2].Observed = false

	// A real mount without a suitable meter is distinct from time on the shelf.
	garageFit, garageRemove := mountPoint("07", "", 1), mountPoint("08", "", 1)
	timeline = append(timeline, Installation{ID: uuid.New(), PartID: wheel, HostID: uuid.New(), Start: garageFit, End: &garageRemove, Revision: 1})
	got = CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	requireMountedMiles(t, "4000", got)
	require.Equal(t, []MountedUsageGapPeriod{{Start: &garageFit, End: garageRemove, Gap: MountNoMeter}}, got.GapPeriods)
	require.Equal(t, []MountedUsageStoragePeriod{{Start: firstEnd, End: garageFit}, {Start: garageRemove, End: secondStart}}, got.StoredPeriods)

	// An ancestor's observed presence leaves the earlier boundary uncertain.
	timeline[1].Observed = true
	got = CalculateMountedUsageWithOptions(tire, timeline, meters, through, options)
	require.Contains(t, got.GapPeriods, MountedUsageGapPeriod{End: firstStart, Gap: MountUnknownStart})
}

func TestMountedUsagePrefersExplicitDirectEvidenceWithinOneDimension(t *testing.T) {
	tire, wheel, bike := uuid.New(), uuid.New(), uuid.New()
	wheelMeter, bikeMeter := uuid.New(), uuid.New()
	start, end := mountPoint("05", "", 1), mountPoint("07", "", 1)
	first, last := mountRecord(start, "1000", "mi"), mountRecord(end, "1250", "mi")
	a, b := mountRecord(start, "15", "mi"), mountRecord(end, "115", "mi")
	timeline := []Installation{
		{ID: uuid.New(), PartID: tire, HostID: wheel, Start: start, End: &end, Revision: 1,
			StartReadings: map[uuid.UUID]uuid.UUID{wheelMeter: a.ID}, EndReadings: map[uuid.UUID]uuid.UUID{wheelMeter: b.ID}},
		{ID: uuid.New(), PartID: wheel, HostID: bike, Start: start, End: &end, Revision: 1,
			StartReadings: map[uuid.UUID]uuid.UUID{bikeMeter: first.ID}, EndReadings: map[uuid.UUID]uuid.UUID{bikeMeter: last.ID}},
	}
	meters := map[uuid.UUID]MountMeter{
		bike:  mountMeter(t, bikeMeter, Distance, Counter, first, last),
		wheel: mountMeter(t, wheelMeter, Distance, Counter, a, b),
	}
	options := MountedUsageOptions{Dimension: Distance, PassiveHosts: map[uuid.UUID]bool{wheel: true}}
	got := CalculateMountedUsageWithOptions(tire, timeline, meters, end, options)
	requireMountedMiles(t, "100", got)
	require.Empty(t, got.GapPeriods)
	a.Unit, b.Unit = "h", "h"
	meters[wheel] = mountMeter(t, wheelMeter, Duration, Counter, a, b)
	got = CalculateMountedUsageWithOptions(tire, timeline, meters, end, options)
	requireMountedMiles(t, "250", got)
	require.Empty(t, got.GapPeriods)
}

func requireMountedMiles(t *testing.T, expected string, got MountedUsage) {
	t.Helper()
	display, err := DisplayQuantity(got.Known, "mi", Distance)
	require.NoError(t, err)
	require.Equal(t, expected, display)
}

func TestMountedUsageDoesNotCountOverlappingMeterEvidenceTwice(t *testing.T) {
	part, host, meterID := uuid.New(), uuid.New(), uuid.New()
	start, firstEnd, secondStart, end := mountPoint("10", "", 1), mountPoint("10", "", 2), mountPoint("10", "", 3), mountPoint("10", "", 4)
	a := mountRecord(start, "100", "km")
	b := mountRecord(firstEnd, "130", "km")
	c := mountRecord(secondStart, "140", "km")
	d := mountRecord(end, "160", "km")
	// The installation timeline itself is disjoint, but linked same-day
	// observations from the two fitments are in contradictory meter order.
	timeline := []Installation{
		{ID: uuid.New(), PartID: part, HostID: host, Start: start, End: &firstEnd, Revision: 1,
			StartReadings: map[uuid.UUID]uuid.UUID{meterID: a.ID}, EndReadings: map[uuid.UUID]uuid.UUID{meterID: c.ID}},
		{ID: uuid.New(), PartID: part, HostID: host, Start: secondStart, End: &end, Revision: 1,
			StartReadings: map[uuid.UUID]uuid.UUID{meterID: b.ID}, EndReadings: map[uuid.UUID]uuid.UUID{meterID: d.ID}},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	meter := mountMeter(t, meterID, Distance, Counter, a, b, c, d)
	result := CalculateMountedUsage(part, timeline, map[uuid.UUID]MountMeter{host: meter}, end)
	require.Equal(t, "60", result.Known)
	require.NotZero(t, result.Gaps&MountUnobservedPeriod)
}

func TestMountedUsagePartialDirectMeterDoesNotHideCompleteAncestor(t *testing.T) {
	part, host, ancestor := uuid.New(), uuid.New(), uuid.New()
	directMeter, ancestorMeter := uuid.New(), uuid.New()
	start, end := mountPoint("01", "09:00", 1), mountPoint("10", "09:00", 1)
	partialStart, partialEnd := mountPoint("03", "09:00", 1), mountPoint("04", "09:00", 1)
	directStart, directEnd := mountRecord(partialStart, "10", "km"), mountRecord(partialEnd, "20", "km")
	ancestorStart, ancestorEnd := mountRecord(start, "1000", "km"), mountRecord(end, "1100", "km")
	timeline := []Installation{
		{ID: uuid.New(), PartID: part, HostID: host, Start: start, End: &end, Revision: 1},
		{ID: uuid.New(), PartID: host, HostID: ancestor, Start: start, End: &end, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	meters := map[uuid.UUID]MountMeter{
		host:     mountMeter(t, directMeter, Distance, Counter, directStart, directEnd),
		ancestor: mountMeter(t, ancestorMeter, Distance, Counter, ancestorStart, ancestorEnd),
	}
	got := CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "100", got.Known)
	require.Empty(t, got.GapPeriods)
	require.Equal(t, end.Date, got.MeasuredThrough)

	// A clipped request wholly covered by the direct meter still prefers it.
	got = CalculateMountedUsageWithOptions(part, timeline, meters, partialEnd, MountedUsageOptions{Dimension: Distance, From: &partialStart})
	require.Equal(t, "10", got.Known)
	require.Empty(t, got.GapPeriods)
}

func TestMountedUsageCompleteDirectAndIncompleteAlternativePrecedence(t *testing.T) {
	part, host, ancestor := uuid.New(), uuid.New(), uuid.New()
	directID, ancestorID := uuid.New(), uuid.New()
	start, middle, end := mountPoint("01", "09:00", 1), mountPoint("04", "09:00", 1), mountPoint("10", "09:00", 1)
	timeline := []Installation{
		{ID: uuid.New(), PartID: part, HostID: host, Start: start, End: &end, Revision: 1},
		{ID: uuid.New(), PartID: host, HostID: ancestor, Start: start, End: &end, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	directStart, directMiddle, directEnd := mountRecord(start, "10", "km"), mountRecord(middle, "20", "km"), mountRecord(end, "30", "km")
	ancestorStart, ancestorMiddle, ancestorEnd := mountRecord(start, "1000", "km"), mountRecord(middle, "1080", "km"), mountRecord(end, "1100", "km")
	meters := map[uuid.UUID]MountMeter{
		host:     mountMeter(t, directID, Distance, Counter, directStart, directMiddle, directEnd),
		ancestor: mountMeter(t, ancestorID, Distance, Counter, ancestorStart, ancestorMiddle, ancestorEnd),
	}
	got := CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "20", got.Known, "complete direct evidence wins even when ancestor differs")
	require.Empty(t, got.GapPeriods)

	meters[host] = mountMeter(t, directID, Distance, Counter, directStart, directMiddle)
	meters[ancestor] = mountMeter(t, ancestorID, Distance, Counter, ancestorStart, ancestorMiddle)
	got = CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "10", got.Known, "incomplete ancestor must not displace partial direct evidence")
	require.Equal(t, MountMissingLastReading, got.Gaps)
	require.Equal(t, []MountedUsageGapPeriod{{Start: &middle, End: end, Gap: MountMissingLastReading}}, got.GapPeriods)

	// A nominally complete ancestor reporting less than the confirmed
	// direct partial usage is contradictory, not a safe complete estimate.
	ancestorEnd.RawValue = "1005"
	meters[ancestor] = mountMeter(t, ancestorID, Distance, Counter, ancestorStart, ancestorEnd)
	got = CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "10", got.Known)
	require.Equal(t, MountMissingLastReading, got.Gaps)
	require.Equal(t, []MountedUsageGapPeriod{{Start: &middle, End: end, Gap: MountMissingLastReading}}, got.GapPeriods)

	// The explicit selected measurement dimension is not interchangeable.
	ancestorEnd.Unit, ancestorStart.Unit = "h", "h"
	meters[ancestor] = mountMeter(t, ancestorID, Duration, Counter, ancestorStart, ancestorEnd)
	got = CalculateMountedUsageWithOptions(part, timeline, meters, end, MountedUsageOptions{Dimension: Distance})
	require.Equal(t, "10", got.Known)
	require.Equal(t, MountMissingLastReading, got.Gaps)
}

func TestMountedUsagePartialDirectCanUseJoinedAncestorWindowsWithoutDoubleCounting(t *testing.T) {
	part, host, ancestor := uuid.New(), uuid.New(), uuid.New()
	directID, ancestorID := uuid.New(), uuid.New()
	start, split, end := mountPoint("01", "09:00", 1), mountPoint("05", "09:00", 1), mountPoint("10", "09:00", 1)
	timeline := []Installation{
		{ID: uuid.New(), PartID: part, HostID: host, Start: start, End: &end, Revision: 1},
		{ID: uuid.New(), PartID: host, HostID: ancestor, Start: start, End: &split, Revision: 1},
		{ID: uuid.New(), PartID: host, HostID: ancestor, Start: split, End: &end, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	meters := map[uuid.UUID]MountMeter{
		host:     mountMeter(t, directID, Distance, Counter, mountRecord(start, "10", "km"), mountRecord(split, "20", "km")),
		ancestor: mountMeter(t, ancestorID, Distance, Counter, mountRecord(start, "1000", "km"), mountRecord(split, "1040", "km"), mountRecord(end, "1100", "km")),
	}
	got := CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "100", got.Known)
	require.Empty(t, got.GapPeriods)
}

func TestMountedUsagePartialDirectAndAncestorCanCoverDisjointWindows(t *testing.T) {
	part, host, ancestor := uuid.New(), uuid.New(), uuid.New()
	directID, ancestorID := uuid.New(), uuid.New()
	start, removal, end := mountPoint("01", "09:00", 1), mountPoint("05", "09:00", 1), mountPoint("10", "09:00", 1)
	timeline := []Installation{
		{ID: uuid.New(), PartID: part, HostID: host, Start: start, End: &end, Revision: 1},
		{ID: uuid.New(), PartID: host, HostID: ancestor, Start: start, End: &removal, Revision: 1},
	}
	require.NoError(t, ValidateInstallations(timeline, installationToday))
	meters := map[uuid.UUID]MountMeter{
		host:     mountMeter(t, directID, Distance, Counter, mountRecord(removal, "10", "km"), mountRecord(end, "20", "km")),
		ancestor: mountMeter(t, ancestorID, Distance, Counter, mountRecord(start, "1000", "km"), mountRecord(removal, "1090", "km")),
	}
	got := CalculateMountedUsage(part, timeline, meters, end)
	require.Equal(t, "100", got.Known)
	require.Empty(t, got.GapPeriods)
}

func TestAdaptiveWinterDistance(t *testing.T) {
	// A04. Two different baselines share one odometer.
	host, meter, part := uuid.New(), uuid.New(), uuid.New()
	first := mountRecord(mountPoint("01", "", 1), "40250", "mi")
	repair := mountRecord(mountPoint("19", "", 1), "41620", "mi")
	fill := mountRecord(mountPoint("20", "", 1), "41820", "mi")
	measure := func(start UsageRecord) MountedUsage {
		meters := map[uuid.UUID]MountMeter{host: mountMeter(t, meter, Distance, Counter, first, repair, fill)}
		installed := []Installation{{ID: uuid.New(), PartID: part, HostID: host, Start: start.At, Revision: 1, StartReadings: map[uuid.UUID]uuid.UUID{meter: start.ID}}}
		return CalculateMountedUsage(part, installed, meters, fill.At)
	}
	for _, tc := range []struct {
		start UsageRecord
		want  string
	}{{first, "1570"}, {repair, "200"}} {
		usage := measure(tc.start)
		require.Zero(t, usage.Gaps)
		got, err := DisplayQuantity(usage.Known, "mi", Distance)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	fill.Transition = &CounterTransition{Kind: Replacement, Unit: "mi"}
	require.NotZero(t, measure(first).Gaps&MountCounterDiscontinuity)
}
