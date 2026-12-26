package garage

import (
	"cmp"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/google/uuid"
)

type MountedUsage struct {
	// Known is empty if no confirmed delta exists. Zero is a measured value.
	Known string
	Gaps  MountedUsageGap
}

type MountedUsageGap uint8

const (
	MountUnknownStart MountedUsageGap = 1 << iota
	MountMissingFirstReading
	MountMissingLastReading
	MountCounterDiscontinuity
	MountUnobservedPeriod
	MountNoMeter
)

type usageBoundary struct {
	at       UsagePoint
	readings map[uuid.UUID]uuid.UUID
}

type usageWindow struct {
	start, end usageBoundary
}

type measuredUsageWindow struct {
	usageWindow
	value      *big.Rat
	continuous bool
}

// MountMeter uses a selected host meter and its confirmed observations. Callers
// choose a meter for each host and usage measure before asking for a total.
// Different measures, such as engine hours and riding time, need separate calls.
type MountMeter struct {
	id      uuid.UUID
	points  map[uuid.UUID]UsageObservation
	windows []measuredUsageWindow
}

func NewMountMeter(id uuid.UUID, records []UsageRecord, history UsageHistory) (MountMeter, error) {
	byID := make(map[uuid.UUID]UsageObservation, len(records))
	for _, record := range records {
		byID[record.ID] = record.UsageObservation
	}
	meter := MountMeter{id: id, points: byID, windows: make([]measuredUsageWindow, 0, len(history.Samples))}
	var previous UsageSample
	var previousPoint UsagePoint
	var previousValue *big.Rat
	for _, sample := range history.Samples {
		record, ok := byID[sample.ID]
		if !ok {
			return MountMeter{}, fmt.Errorf("%w: a confirmed sample has no matching observation", ErrUsageInput)
		}
		end := usageBoundary{at: record.At}
		exact := sample.Known
		if history.Mode == Trips {
			exact = sample.Normalized
		}
		value, ok := new(big.Rat).SetString(exact)
		if !ok || value.Sign() < 0 {
			return MountMeter{}, fmt.Errorf("%w: invalid confirmed amount", ErrUsageInput)
		}
		switch history.Mode {
		case Counter:
			if previousValue != nil {
				if value.Cmp(previousValue) < 0 || CompareUsagePoints(previousPoint, record.At) >= 0 {
					return MountMeter{}, fmt.Errorf("%w: confirmed counter deltas must be ordered and nonnegative", ErrUsageInput)
				}
				start := usageBoundary{at: previousPoint}
				meter.windows = append(meter.windows, measuredUsageWindow{
					usageWindow{start, end}, new(big.Rat).Sub(value, previousValue), sample.Continuity == previous.Continuity,
				})
			}
		case Trips:
			if record.TripStart == nil || CompareUsagePoints(*record.TripStart, record.At) >= 0 ||
				(previousValue != nil && CompareUsagePoints(previousPoint, *record.TripStart) > 0) {
				return MountMeter{}, fmt.Errorf("%w: invalid confirmed trip window", ErrUsageInput)
			}
			start := usageBoundary{at: *record.TripStart}
			meter.windows = append(meter.windows, measuredUsageWindow{usageWindow{start, end}, value, true})
		default:
			return MountMeter{}, fmt.Errorf("%w: unknown meter mode", ErrUsageInput)
		}
		previous, previousPoint, previousValue = sample, record.At, value
	}
	return meter, nil
}

// CalculateMountedUsage adds only measured intervals that fit entirely within
// a component's mount windows. Ancestor meters cover nested assemblies only
// during the time those assemblies were themselves fitted. Assumes a validated
// installation timeline and one selected meter on each applicable host.
func CalculateMountedUsage(partID uuid.UUID, timeline []Installation, meters map[uuid.UUID]MountMeter, through UsagePoint) MountedUsage {
	byPart := make(map[uuid.UUID][]Installation)
	for _, installed := range timeline {
		if !installed.Voided && CompareUsagePoints(installed.Start, through) < 0 {
			byPart[installed.PartID] = append(byPart[installed.PartID], installed)
		}
	}
	for _, intervals := range byPart {
		slices.SortFunc(intervals, func(a, b Installation) int { return CompareUsagePoints(a.Start, b.Start) })
	}
	measured := make(map[uuid.UUID][]usageWindow)
	total := new(big.Rat)
	var result MountedUsage
	confirmed := false
	for _, installed := range byPart[partID] {
		window := installationWindow(installed, through)
		mapped := mapMountWindow(installed.HostID, window, byPart, meters, measured, through)
		if installed.Observed {
			result.Gaps |= MountUnknownStart
		}
		if !mapped {
			result.Gaps |= MountNoMeter
		}
	}
	for hostID, windows := range measured {
		meter := meters[hostID]
		for _, window := range joinUsageWindows(windows) {
			known, gaps := meter.addWindow(total, window)
			confirmed = confirmed || known
			result.Gaps |= gaps
		}
	}
	if confirmed {
		result.Known = total.RatString()
	}
	return result
}

func installationWindow(installed Installation, through UsagePoint) usageWindow {
	window := usageWindow{usageBoundary{installed.Start, installed.StartReadings}, usageBoundary{at: through}}
	if installed.End != nil && CompareUsagePoints(*installed.End, through) <= 0 {
		window.end = usageBoundary{*installed.End, installed.EndReadings}
	}
	return window
}

func mapMountWindow(hostID uuid.UUID, window usageWindow, byPart map[uuid.UUID][]Installation, meters map[uuid.UUID]MountMeter, measured map[uuid.UUID][]usageWindow, through UsagePoint) bool {
	if _, exists := meters[hostID]; exists {
		measured[hostID] = append(measured[hostID], window)
		return true
	}
	coveredThrough := window.start.at
	complete := true
	for _, installed := range byPart[hostID] {
		parent := installationWindow(installed, through)
		intersection := window
		switch order := CompareUsagePoints(parent.start.at, intersection.start.at); {
		case order > 0:
			intersection.start = parent.start
		case order == 0:
			intersection.start = mergeBoundaryEvidence(intersection.start, parent.start)
		}
		switch order := CompareUsagePoints(parent.end.at, intersection.end.at); {
		case order < 0:
			intersection.end = parent.end
		case order == 0:
			intersection.end = mergeBoundaryEvidence(intersection.end, parent.end)
		}
		if CompareUsagePoints(intersection.start.at, intersection.end.at) >= 0 {
			continue
		}
		mapped := mapMountWindow(installed.HostID, intersection, byPart, meters, measured, through)
		complete = complete && CompareUsagePoints(intersection.start.at, coveredThrough) == 0 && mapped
		coveredThrough = intersection.end.at
	}
	return complete && CompareUsagePoints(coveredThrough, window.end.at) == 0
}

func mergeBoundaryEvidence(a, b usageBoundary) usageBoundary {
	if a.at.Time == "" {
		a.at.Time = b.at.Time
	}
	if len(a.readings) == 0 {
		a.readings = b.readings
		return a
	}
	if len(b.readings) == 0 {
		return a
	}
	a.readings = maps.Clone(a.readings)
	for meter, reading := range b.readings {
		if earlier, exists := a.readings[meter]; exists && earlier != reading {
			a.readings[meter] = uuid.Nil
		} else {
			a.readings[meter] = reading
		}
	}
	return a
}

func joinUsageWindows(windows []usageWindow) []usageWindow {
	slices.SortFunc(windows, func(a, b usageWindow) int { return CompareUsagePoints(a.start.at, b.start.at) })
	joined := windows[:0]
	for _, window := range windows {
		if len(joined) > 0 && CompareUsagePoints(window.start.at, joined[len(joined)-1].end.at) == 0 {
			joined[len(joined)-1].end = window.end
			continue
		}
		joined = append(joined, window)
	}
	return joined
}

func (m MountMeter) addWindow(total *big.Rat, mounted usageWindow) (known bool, gaps MountedUsageGap) {
	var coveredThrough UsagePoint
	gaps = MountMissingFirstReading | MountMissingLastReading
	for _, measured := range m.windows {
		if measured.end.at.Date > mounted.end.at.Date {
			break
		}
		start, startComparable := m.compareBoundary(mounted.start, measured.start.at)
		end, endComparable := m.compareBoundary(mounted.end, measured.end.at)
		if !startComparable || !endComparable || start > 0 || end < 0 {
			continue
		}
		if start == 0 {
			gaps &^= MountMissingFirstReading
		}
		if end == 0 {
			gaps &^= MountMissingLastReading
		}
		if coveredThrough.Date != "" && CompareUsagePoints(coveredThrough, measured.start.at) != 0 {
			gaps |= MountUnobservedPeriod
		}
		if !measured.continuous {
			gaps |= MountCounterDiscontinuity
		}
		total.Add(total, measured.value)
		known = known || measured.continuous || measured.value.Sign() > 0
		coveredThrough = measured.end.at
	}
	return known, gaps
}

// Only a linked reading makes event chronology comparable to meter order.
// Otherwise an event and a reading on the same day need two known local times.
func (m MountMeter) compareBoundary(event usageBoundary, observed UsagePoint) (int, bool) {
	if order := cmp.Compare(event.at.Date, observed.Date); order != 0 {
		return order, true
	}
	if linked, exists := m.points[event.readings[m.id]]; exists && linked.At.Date == event.at.Date &&
		(event.at.Time == "" || linked.At.Time == "" || event.at.Time == linked.At.Time) {
		return CompareUsagePoints(linked.At, observed), true
	}
	if event.at.Time != "" && observed.Time != "" {
		return cmp.Compare(event.at.Time, observed.Time), true
	}
	return 0, false
}
