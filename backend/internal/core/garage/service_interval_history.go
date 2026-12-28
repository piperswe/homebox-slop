package garage

import (
	"cmp"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
)

// ServiceTarget identifies the work on one item. A nil role targets the
// whole item. Roles identify equipment and position, not physical parts.
type ServiceTarget struct {
	RoleID    uuid.UUID `json:"roleId"`
	Operation string    `json:"operation"`
	Effect    string    `json:"effect"`
}

// ServicePoint preserves incomplete dates. Same-day order is usable only if
// the source provides a common ordering for both points being compared.
type ServicePoint struct {
	Dates      ServiceDateRange `json:"dates"`
	Order      int              `json:"order,omitempty"`
	OrderMeter uuid.UUID        `json:"orderMeterId,omitempty"`
	LocalTime  string           `json:"localTime,omitempty"`
	Visit      uuid.UUID        `json:"visitId,omitempty"`
}

func (p ServicePoint) validate() error {
	if p.Order < 0 || (p.Order > 0 && !p.Dates.exact()) {
		return fmt.Errorf("%w: order requires an exact service date", ErrServiceInterval)
	}
	if p.LocalTime != "" {
		value, err := time.Parse("15:04", p.LocalTime)
		if err != nil || !p.Dates.exact() || value.Format("15:04") != p.LocalTime {
			return fmt.Errorf("%w: use a local time of day for an exact service date", ErrServiceInterval)
		}
	}
	return p.Dates.validate()
}

func dayPoint(date string, order int) ServicePoint {
	return ServicePoint{Dates: ServiceDateRange{Earliest: date, Latest: date}, Order: order}
}

func usageSchedulePoint(point UsagePoint, meterID uuid.UUID) ServicePoint {
	out := dayPoint(point.Date, point.Order)
	out.OrderMeter, out.LocalTime = meterID, point.Time
	return out
}

// After reports whether the evidence establishes p as later than other.
func (p ServicePoint) After(other ServicePoint) bool {
	order, known := compareServicePoints(p, other)
	return known && order > 0
}

func compareServicePoints(a, b ServicePoint) (order int, known bool) {
	if a.Visit != uuid.Nil && a.Visit == b.Visit && a.Dates == b.Dates {
		return 0, true
	}
	if a.Dates.Earliest == "" || b.Dates.Earliest == "" {
		return 0, false
	}
	switch {
	case a.Dates.Latest < b.Dates.Earliest:
		return -1, true
	case a.Dates.Earliest > b.Dates.Latest:
		return 1, true
	}
	if a.Dates.exact() && a.Dates == b.Dates {
		if a.LocalTime != "" && b.LocalTime != "" && a.LocalTime != b.LocalTime {
			return cmp.Compare(a.LocalTime, b.LocalTime), true
		}
		if a.Order > 0 && b.Order > 0 && a.OrderMeter == b.OrderMeter {
			return cmp.Compare(a.Order, b.Order), true
		}
	}
	return 0, false
}

type ServiceUsageAnchor struct {
	ReadingID uuid.UUID `json:"readingId,omitempty"`
	// Lifetime is a verified, exact normalized lifetime total. It may come
	// from a historical record without creating an observation in the meter.
	Lifetime string `json:"lifetime,omitempty"`
}

type ServiceIntervalPhase string

const (
	ServicePhaseInitial    ServiceIntervalPhase = "initial"
	ServicePhaseSubsequent ServiceIntervalPhase = "subsequent"
)

type ServiceStartingBaseline struct {
	ID    uuid.UUID                        `json:"id"`
	At    ServicePoint                     `json:"at"`
	Usage map[uuid.UUID]ServiceUsageAnchor `json:"usage,omitempty"`
	Phase ServiceIntervalPhase             `json:"phase,omitempty"`
}

type ServiceCompletion struct {
	ID       uuid.UUID
	Target   ServiceTarget
	At       ServicePoint
	Usage    map[uuid.UUID]ServiceUsageAnchor
	Verified bool
}

type intervalBaseline struct {
	id         uuid.UUID
	point      ServicePoint
	usage      map[uuid.UUID]ServiceUsageAnchor
	phase      ServiceIntervalPhase
	completed  bool
	verified   bool
	unresolved bool
}

func startingIntervalBaseline(start *ServiceStartingBaseline) intervalBaseline {
	if start == nil {
		return intervalBaseline{}
	}
	return intervalBaseline{id: start.ID, point: start.At, usage: start.Usage, phase: start.Phase, verified: true}
}

func completedIntervalBaseline(line ServiceCompletion) intervalBaseline {
	return intervalBaseline{
		id: line.ID, point: line.At, usage: line.Usage, phase: ServicePhaseSubsequent, completed: true, verified: line.Verified,
	}
}

// latestIntervalBaseline accepts a later record only when it can be ordered
// against every other candidate. The ordering does not depend on input order,
// creation date, or UUID, including when older service is backfilled.
func latestIntervalBaseline(target ServiceTarget, start *ServiceStartingBaseline, input ServiceIntervalInputs, eligibleFrom string) (intervalBaseline, error) {
	first := startingIntervalBaseline(start)
	today := input.Today
	candidates := []intervalBaseline{}
	if start != nil {
		if err := first.point.validate(); err != nil {
			return intervalBaseline{}, err
		}
		if start.ID == uuid.Nil {
			return intervalBaseline{}, fmt.Errorf("%w: starting baseline must have an identity", ErrServiceInterval)
		}
		if first.point.Dates.Latest > today {
			return intervalBaseline{unresolved: true}, nil
		}
		if first.point.Dates.Earliest != "" {
			candidates = append(candidates, first)
		}
	}
	for _, line := range input.Completions {
		if line.Target != target {
			continue
		}
		if err := line.At.validate(); err != nil {
			return intervalBaseline{}, err
		}
		bounds := line.At.Dates
		if bounds.Earliest > today || (eligibleFrom != "" && bounds.Latest != "" && bounds.Latest < eligibleFrom) {
			continue
		}
		candidate := completedIntervalBaseline(line)
		candidate.verified = candidate.verified && bounds.Latest != "" && bounds.Latest <= today && (eligibleFrom == "" || bounds.Earliest >= eligibleFrom)
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return first, nil
	}
	if first.point.Dates.Earliest == "" && len(first.usage) != 0 {
		return resolveUndatedIntervalBaseline(first, candidates, input)
	}
	return mostRecentIntervalBaseline(candidates), nil
}

func mostRecentIntervalBaseline(candidates []intervalBaseline) intervalBaseline {
	latest := candidates[0]
	for _, candidate := range candidates[1:] {
		order, known := compareServicePoints(candidate.point, latest.point)
		if known && order > 0 {
			latest = candidate
		} else if !known && candidate.point.Dates.Earliest > latest.point.Dates.Earliest {
			// A wider date range may point to the latest candidate to verify.
			// Choosing it here only suggests which evidence to check below.
			latest = candidate
		}
	}
	if !latest.verified || latest.id == uuid.Nil {
		return intervalBaseline{unresolved: true}
	}
	for _, candidate := range candidates {
		if candidate.id == latest.id {
			continue
		}
		order, known := compareServicePoints(latest.point, candidate.point)
		if !known || order < 0 || (order == 0 && !equivalentIntervalBaselines(latest, candidate)) {
			return intervalBaseline{unresolved: true}
		}
		if order == 0 && candidate.id.String() < latest.id.String() {
			latest = candidate
		}
	}
	return latest
}

// The latest known lower bound and earliest known upper bound place the
// undated assertion among dated visits, including visits with no reading.
type intervalBaselineBoundary struct {
	day    string
	points []ServicePoint
}

func (b *intervalBaselineBoundary) add(point ServicePoint, direction int) {
	day := point.Dates.Earliest
	if direction > 0 {
		day = point.Dates.Latest
	}
	if day == "" {
		return
	}
	if b.day == "" || cmp.Compare(day, b.day) == -direction {
		b.day, b.points = day, b.points[:0]
	}
	if day == b.day && point.Dates.exact() {
		b.points = append(b.points, point)
	}
}

func (b intervalBaselineBoundary) proves(point ServicePoint, direction int) bool {
	day := point.Dates.Latest
	if direction > 0 {
		day = point.Dates.Earliest
	}
	if day == "" || b.day == "" {
		return false
	}
	order := cmp.Compare(day, b.day)
	if order != 0 {
		return order == direction
	}
	for _, bound := range b.points {
		if order, known := compareServicePoints(point, bound); known && (order == direction || order == 0) {
			return true
		}
	}
	return false
}

func resolveUndatedIntervalBaseline(start intervalBaseline, candidates []intervalBaseline, input ServiceIntervalInputs) (intervalBaseline, error) {
	var older, newer intervalBaselineBoundary
	measured := make(map[uuid.UUID]int)
	for _, candidate := range candidates {
		if !candidate.verified {
			continue
		}
		order, conflict, err := compareUndatedStart(candidate, start, input)
		if err != nil {
			return intervalBaseline{}, err
		}
		if conflict {
			return intervalBaseline{unresolved: true}, nil
		}
		measured[candidate.id] = order
		switch order {
		case -1:
			older.add(candidate.point, -1)
		case 1:
			newer.add(candidate.point, 1)
		}
	}
	possible := make([]intervalBaseline, 0, len(candidates))
	for _, candidate := range candidates {
		prior := measured[candidate.id] < 0 || older.proves(candidate.point, -1)
		if !prior {
			possible = append(possible, candidate)
		} else if measured[candidate.id] > 0 || newer.proves(candidate.point, 1) {
			return intervalBaseline{unresolved: true}, nil
		}
	}
	if len(possible) == 0 {
		return start, nil
	}
	latest := mostRecentIntervalBaseline(possible)
	if latest.unresolved || (measured[latest.id] <= 0 && !newer.proves(latest.point, 1)) {
		return intervalBaseline{unresolved: true}, nil
	}
	return latest, nil
}

func compareUndatedStart(work, start intervalBaseline, input ServiceIntervalInputs) (int, bool, error) {
	order := 0
	for meterID, startAnchor := range start.usage {
		workAnchor, ok := work.usage[meterID]
		if !ok {
			continue
		}
		history := input.Meters[meterID]
		startValue, err := serviceLifetimeAt(start.point, startAnchor, history, input.Today)
		if err != nil {
			return 0, false, err
		}
		workValue, err := serviceLifetimeAt(work.point, workAnchor, history, input.Today)
		if err != nil {
			return 0, false, err
		}
		if startValue == nil || workValue == nil {
			continue
		}
		if compared := workValue.Cmp(startValue); compared != 0 {
			if order != 0 && order != compared {
				return 0, true, nil
			}
			order = compared
		}
	}
	return order, false, nil
}

func equivalentIntervalBaselines(a, b intervalBaseline) bool {
	return a.verified && b.verified && a.completed && b.completed && maps.Equal(a.usage, b.usage)
}
