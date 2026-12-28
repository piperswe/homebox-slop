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
	Known           string
	MeasuredThrough string // Collection-local date of the last observation contributing to Known.
	Gaps            MountedUsageGap
	GapPeriods      []MountedUsageGapPeriod
	StoredPeriods   []MountedUsageStoragePeriod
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

type MountedUsageGapPeriod struct {
	Start *UsagePoint
	End   UsagePoint
	Gap   MountedUsageGap
}

type MountedUsageStoragePeriod struct {
	Start UsagePoint `json:"start"`
	End   UsagePoint `json:"end"`
}

// PassiveHosts follow their containing installation for this measure. A
// confirmed removal starts a storage interval until the next fit.
type MountedUsageOptions struct {
	Dimension    Dimension
	PassiveHosts map[uuid.UUID]bool
	// From clips the exact fitment windows before selecting measured intervals.
	// Its order belongs to the installation timeline, not to any host meter.
	From *UsagePoint
}

type usageBoundary struct {
	at       UsagePoint
	readings map[uuid.UUID]uuid.UUID
	asOf     bool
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
	id        uuid.UUID
	dimension Dimension
	points    map[uuid.UUID]UsageObservation
	windows   []measuredUsageWindow
}

func NewMountMeter(id uuid.UUID, records []UsageRecord, history UsageHistory) (MountMeter, error) {
	byID := make(map[uuid.UUID]UsageObservation, len(records))
	for _, record := range records {
		byID[record.ID] = record.UsageObservation
	}
	meter := MountMeter{id: id, dimension: history.Dimension, points: byID, windows: make([]measuredUsageWindow, 0, len(history.Samples))}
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
	return CalculateMountedUsageWithOptions(partID, timeline, meters, through, MountedUsageOptions{})
}

func CalculateMountedUsageWithOptions(partID uuid.UUID, timeline []Installation, meters map[uuid.UUID]MountMeter, through UsagePoint, options MountedUsageOptions) MountedUsage {
	byPart := make(map[uuid.UUID][]Installation)
	for _, installed := range timeline {
		if !installed.Voided && compareMountCutoff(installed.Start, through) < 0 {
			byPart[installed.PartID] = append(byPart[installed.PartID], installed)
		}
	}
	for _, intervals := range byPart {
		slices.SortFunc(intervals, func(a, b Installation) int { return CompareUsagePoints(a.Start, b.Start) })
	}
	calculation := mountedUsageCalculation{byPart: byPart, meters: matchingMountMeters(meters, options.Dimension), passive: options.PassiveHosts,
		selected: make(map[uuid.UUID][]usageWindow), through: through}
	byHost := make(map[uuid.UUID][]usageWindow)
	for _, installed := range byPart[partID] {
		if installed.Observed {
			calculation.result.addGap(MountUnknownStart, nil, installed.Start)
		}
		window := installationWindow(installed, through)
		if options.From != nil {
			if compareMountCutoff(window.end.at, *options.From) <= 0 {
				continue
			}
			if compareMountCutoff(window.start.at, *options.From) < 0 {
				window.start = usageBoundary{at: *options.From}
			}
		}
		byHost[installed.HostID] = append(byHost[installed.HostID], window)
	}
	for host, windows := range byHost {
		for _, window := range joinUsageWindows(windows) {
			calculation.collect(host, window)
		}
	}
	calculation.measureSelected()
	for _, window := range joinUsageWindows(calculation.stored) {
		calculation.result.StoredPeriods = append(calculation.result.StoredPeriods, MountedUsageStoragePeriod{Start: window.start.at, End: window.end.at})
	}
	if options.From != nil {
		calculation.result.clipMountedGaps(*options.From)
	}
	slices.SortFunc(calculation.result.GapPeriods, compareMountedUsageGaps)
	calculation.result.GapPeriods = slices.CompactFunc(calculation.result.GapPeriods, func(a, b MountedUsageGapPeriod) bool {
		return compareMountedUsageGaps(a, b) == 0
	})
	return calculation.result
}

func (result *MountedUsage) clipMountedGaps(from UsagePoint) {
	periods := result.GapPeriods[:0]
	result.Gaps = 0
	for _, gap := range result.GapPeriods {
		if compareMountCutoff(gap.End, from) <= 0 {
			continue
		}
		if gap.Start == nil || compareMountCutoff(*gap.Start, from) < 0 {
			gap.Start = &from
		}
		periods = append(periods, gap)
		result.Gaps |= gap.Gap
	}
	result.GapPeriods = periods
}

func matchingMountMeters(meters map[uuid.UUID]MountMeter, dimension Dimension) map[uuid.UUID]MountMeter {
	if dimension == "" {
		for _, meter := range meters {
			if dimension != "" && dimension != meter.dimension {
				return nil
			}
			dimension = meter.dimension
		}
	}
	matched := make(map[uuid.UUID]MountMeter, len(meters))
	for host, meter := range meters {
		if meter.dimension == dimension {
			matched[host] = meter
		}
	}
	return matched
}

func compareMountCutoff(at, through UsagePoint) int {
	if at.Date == through.Date && at.Time != "" && through.Time != "" && at.Time != through.Time {
		return cmp.Compare(at.Time, through.Time)
	}
	return CompareUsagePoints(at, through)
}

func installationWindow(installed Installation, through UsagePoint) usageWindow {
	window := usageWindow{usageBoundary{at: installed.Start, readings: installed.StartReadings}, usageBoundary{at: through, asOf: true}}
	if installed.End != nil && compareMountCutoff(*installed.End, through) <= 0 {
		window.end = usageBoundary{at: *installed.End, readings: installed.EndReadings}
	}
	return window
}

type mountedUsageCalculation struct {
	byPart   map[uuid.UUID][]Installation
	meters   map[uuid.UUID]MountMeter
	passive  map[uuid.UUID]bool
	selected map[uuid.UUID][]usageWindow
	stored   []usageWindow
	through  UsagePoint
	result   MountedUsage
}

func (c *mountedUsageCalculation) collect(host uuid.UUID, window usageWindow) {
	parents := c.byPart[host]
	meter, exists := c.meters[host]
	useDirect := exists && !c.passive[host]
	if exists && c.passive[host] && meter.hasLinkedMeasurement(window) {
		c.selected[host] = append(c.selected[host], window)
		return
	}
	if useDirect && (len(parents) == 0 || meter.hasMeasurement(window)) {
		// Keep complete direct measurements authoritative. A partial direct
		// meter must not hide a completely measured route through ancestors,
		// but retain its evidence if the alternative also leaves gaps.
		if len(parents) > 0 {
			directTotal, complete := meter.measureWindow(window)
			if !complete && c.collectCompleteParentRoute(host, window, directTotal) {
				return
			}
		}
		c.selected[host] = append(c.selected[host], window)
		return
	}
	c.collectParents(host, window, useDirect)
}

// Try the existing ancestor traversal without committing any provisional
// gaps, windows or storage periods to the actual result. Accept the route
// only when it accounts for the window without gaps; never sum overlapping
// direct and ancestor observations or discard a partial direct measurement
// in favor of another incomplete estimate or a total below already confirmed
// direct usage in the same normalized dimension.
func (c *mountedUsageCalculation) collectCompleteParentRoute(host uuid.UUID, window usageWindow, directTotal *big.Rat) bool {
	alternative := mountedUsageCalculation{
		byPart: c.byPart, meters: c.meters, passive: c.passive, through: c.through,
		selected: make(map[uuid.UUID][]usageWindow),
	}
	alternative.collectParents(host, window, true)
	total, confirmed := alternative.measureSelected()
	if !confirmed || alternative.result.Gaps != 0 || total.Cmp(directTotal) < 0 {
		return false
	}
	for host, windows := range alternative.selected {
		c.selected[host] = append(c.selected[host], windows...)
	}
	c.stored = append(c.stored, alternative.stored...)
	return true
}

func (c *mountedUsageCalculation) measureSelected() (total *big.Rat, confirmed bool) {
	total = new(big.Rat)
	for host, windows := range c.selected {
		meter := c.meters[host]
		counted := make(map[int]bool)
		joined := joinUsageWindows(windows)
		c.selected[host] = joined
		for _, window := range joined {
			known := meter.addWindow(total, window, &c.result, counted)
			confirmed = confirmed || known
		}
	}
	if confirmed {
		c.result.Known = total.RatString()
	}
	return total, confirmed
}

func (c *mountedUsageCalculation) collectParents(host uuid.UUID, window usageWindow, useDirect bool) {
	parents := c.byPart[host]
	coveredThrough := window.start
	stored := false
	for _, installed := range parents {
		parent := installationWindow(installed, c.through)
		removed := installed.End != nil && !parent.end.asOf
		if CompareUsagePoints(parent.end.at, window.start.at) <= 0 {
			stored = c.passive[host] && removed
			continue
		}
		if CompareUsagePoints(parent.start.at, window.end.at) >= 0 {
			if stored && installed.Observed && CompareUsagePoints(coveredThrough.at, window.end.at) < 0 {
				c.result.addGap(MountUnknownStart, &coveredThrough.at, window.end.at)
				return
			}
			break
		}
		intersection := intersectUsageWindows(window, parent)
		if stored && installed.Observed {
			if CompareUsagePoints(coveredThrough.at, intersection.start.at) < 0 {
				c.result.addGap(MountUnknownStart, &coveredThrough.at, intersection.start.at)
			}
		} else {
			c.collectUnmapped(host, usageWindow{coveredThrough, intersection.start}, useDirect, stored)
			if installed.Observed && CompareUsagePoints(window.start.at, parent.start.at) <= 0 {
				c.result.addGap(MountUnknownStart, nil, installed.Start)
			}
		}
		c.collect(installed.HostID, intersection)
		coveredThrough = intersection.end
		stored = c.passive[host] && removed
	}
	c.collectUnmapped(host, usageWindow{coveredThrough, window.end}, useDirect, stored)
}

func (m MountMeter) hasLinkedMeasurement(window usageWindow) bool {
	for _, boundary := range []usageBoundary{window.start, window.end} {
		observation, exists := m.points[boundary.readings[m.id]]
		if !exists || !matchesLinkedReading(boundary, observation.At) {
			return false
		}
	}
	return m.hasMeasurement(window)
}

func (c *mountedUsageCalculation) collectUnmapped(host uuid.UUID, window usageWindow, useDirect, stored bool) {
	if CompareUsagePoints(window.start.at, window.end.at) >= 0 {
		return
	}
	if stored {
		c.stored = append(c.stored, window)
		return
	}
	if useDirect {
		c.selected[host] = append(c.selected[host], window)
		return
	}
	c.result.addGap(MountNoMeter, &window.start.at, window.end.at)
}

func intersectUsageWindows(window, parent usageWindow) usageWindow {
	switch order := CompareUsagePoints(parent.start.at, window.start.at); {
	case order > 0:
		window.start = parent.start
	case order == 0:
		window.start = mergeBoundaryEvidence(window.start, parent.start)
	}
	switch order := CompareUsagePoints(parent.end.at, window.end.at); {
	case order < 0:
		window.end = parent.end
	case order == 0:
		window.end = mergeBoundaryEvidence(window.end, parent.end)
	}
	return window
}

func mergeBoundaryEvidence(a, b usageBoundary) usageBoundary {
	if a.asOf != b.asOf {
		if a.asOf {
			return b
		}
		return a
	}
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

func (result *MountedUsage) addGap(gap MountedUsageGap, start *UsagePoint, end UsagePoint) {
	if start != nil {
		start = new(*start)
	}
	result.Gaps |= gap
	result.GapPeriods = append(result.GapPeriods, MountedUsageGapPeriod{Start: start, End: end, Gap: gap})
}

func compareMountedUsageGaps(a, b MountedUsageGapPeriod) int {
	var first, second UsagePoint
	if a.Start != nil {
		first = *a.Start
	}
	if b.Start != nil {
		second = *b.Start
	}
	return cmp.Or(CompareUsagePoints(first, second), cmp.Compare(first.Time, second.Time),
		CompareUsagePoints(a.End, b.End), cmp.Compare(a.End.Time, b.End.Time), cmp.Compare(a.Gap, b.Gap))
}

func (m MountMeter) hasMeasurement(mounted usageWindow) bool {
	for _, measured := range m.windows {
		if measured.end.at.Date > mounted.end.at.Date {
			break
		}
		_, _, contained := m.containsWindow(mounted, measured)
		if contained && (measured.continuous || measured.value.Sign() > 0) {
			return true
		}
	}
	return false
}

func (m MountMeter) measureWindow(window usageWindow) (*big.Rat, bool) {
	var result MountedUsage
	total := new(big.Rat)
	known := m.addWindow(total, window, &result, make(map[int]bool))
	return total, known && result.Gaps == 0
}

func (m MountMeter) containsWindow(mounted usageWindow, measured measuredUsageWindow) (start, end int, contained bool) {
	start, startComparable := m.compareBoundary(mounted.start, measured.start.at)
	end, endComparable := m.compareBoundary(mounted.end, measured.end.at)
	return start, end, startComparable && endComparable && start <= 0 && end >= 0
}

func (m MountMeter) addWindow(total *big.Rat, mounted usageWindow, result *MountedUsage, counted map[int]bool) (known bool) {
	var coveredThrough UsagePoint
	var reachedEnd bool
	for i, measured := range m.windows {
		if measured.end.at.Date > mounted.end.at.Date {
			break
		}
		start, end, contained := m.containsWindow(mounted, measured)
		if !contained {
			continue
		}
		if coveredThrough.Date == "" {
			if start != 0 {
				result.addGap(MountMissingFirstReading, &mounted.start.at, measured.start.at)
			}
		} else if CompareUsagePoints(coveredThrough, measured.start.at) != 0 {
			result.addGap(MountUnobservedPeriod, &coveredThrough, measured.start.at)
		}
		if !measured.continuous {
			result.addGap(MountCounterDiscontinuity, &measured.start.at, measured.end.at)
		}
		if counted[i] {
			// Contradictory same-day boundary evidence can make physically
			// disjoint fitments select the same meter interval. Count the
			// interval once and surface the uncertainty.
			result.addGap(MountUnobservedPeriod, &measured.start.at, measured.end.at)
		} else {
			total.Add(total, measured.value)
			counted[i] = true
		}
		if measured.continuous || measured.value.Sign() > 0 {
			known = true
			result.MeasuredThrough = max(result.MeasuredThrough, measured.end.at.Date)
		}
		coveredThrough = measured.end.at
		reachedEnd = end == 0
	}
	if coveredThrough.Date == "" {
		result.addGap(MountMissingFirstReading, &mounted.start.at, mounted.end.at)
		coveredThrough = mounted.start.at
	}
	if !reachedEnd {
		result.addGap(MountMissingLastReading, &coveredThrough, mounted.end.at)
	}
	return known
}

// Only a linked reading makes event chronology comparable to meter order.
// Otherwise an event and a reading on the same day need two known local times.
func (m MountMeter) compareBoundary(event usageBoundary, observed UsagePoint) (int, bool) {
	if order := cmp.Compare(event.at.Date, observed.Date); order != 0 {
		return order, true
	}
	// An as-of cutoff can include a dated observation without a clock. A
	// physical fit or removal still needs comparable times or linked evidence.
	if event.asOf {
		if event.at.Time == "" || observed.Time == "" {
			return 0, true
		}
		return cmp.Compare(event.at.Time, observed.Time), true
	}
	if linked, exists := m.points[event.readings[m.id]]; exists && matchesLinkedReading(event, linked.At) {
		return CompareUsagePoints(linked.At, observed), true
	}
	if event.at.Time != "" && observed.Time != "" {
		return cmp.Compare(event.at.Time, observed.Time), true
	}
	return 0, false
}

func matchesLinkedReading(event usageBoundary, at UsagePoint) bool {
	return event.at.Date == at.Date && (event.at.Time == "" || at.Time == "" || event.at.Time == at.Time)
}
