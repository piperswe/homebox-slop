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
func latestIntervalBaseline(target ServiceTarget, start *ServiceStartingBaseline, lines []ServiceCompletion, today, eligibleFrom string) (intervalBaseline, error) {
	first := startingIntervalBaseline(start)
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
		// An undated starting assertion supplies fallback facts. It does not
		// compete with an actual service whose effective day is known.
		if first.point.Dates.Earliest != "" {
			candidates = append(candidates, first)
		}
	}
	for _, line := range lines {
		if line.Target != target {
			continue
		}
		if err := line.At.validate(); err != nil {
			return intervalBaseline{}, err
		}
		bounds := line.At.Dates
		if bounds.Earliest > today || (eligibleFrom != "" && (bounds.Latest == "" || bounds.Latest < eligibleFrom)) {
			continue
		}
		candidate := completedIntervalBaseline(line)
		candidate.verified = candidate.verified && bounds.Latest <= today && (eligibleFrom == "" || bounds.Earliest >= eligibleFrom)
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return first, nil
	}
	return mostRecentIntervalBaseline(candidates), nil
}

func mostRecentIntervalBaseline(candidates []intervalBaseline) intervalBaseline {
	latest := candidates[0]
	for _, candidate := range candidates[1:] {
		if order, known := compareServicePoints(candidate.point, latest.point); known && order > 0 {
			latest = candidate
			continue
		}
		// Ordering by the lower end of the bounds identifies a candidate to
		// verify below. Overlap on its own never proves a reset.
		if candidate.point.Dates.Earliest > latest.point.Dates.Earliest {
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

func equivalentIntervalBaselines(a, b intervalBaseline) bool {
	return a.verified && b.verified && a.completed && b.completed && maps.Equal(a.usage, b.usage)
}
