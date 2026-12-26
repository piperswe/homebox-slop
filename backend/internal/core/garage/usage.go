package garage

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
)

type MeterMode string

const (
	Counter MeterMode = "counter"
	Trips   MeterMode = "trips"
)

type TransitionKind string

const (
	Replacement TransitionKind = "replacement"
	Rollover    TransitionKind = "rollover"
)

// UsagePoint is a local calendar point in the collection's time zone. Order
// distinguishes observations on the same day, including date-only entries.
type UsagePoint struct {
	Date  string `json:"date"`
	Time  string `json:"time,omitempty" extensions:"x-nullable,x-omitempty"`
	Order int    `json:"order"`
}

func (p UsagePoint) Validate(today string) error {
	date, err := time.Parse(time.DateOnly, p.Date)
	if err != nil || date.Year() < 1800 || p.Date > today || p.Order < 1 || p.Order > 1_000_000 {
		return fmt.Errorf("%w: enter a valid observed date and an order from 1 to 1000000", ErrUsageInput)
	}
	if p.Time != "" {
		parsed, err := time.Parse("15:04", p.Time)
		if err != nil || parsed.Format("15:04") != p.Time {
			return fmt.Errorf("%w: enter the local observation time as HH:MM", ErrUsageInput)
		}
	}
	return nil
}

func CompareUsagePoints(a, b UsagePoint) int {
	if byDate := cmp.Compare(a.Date, b.Date); byDate != 0 {
		return byDate
	}
	return cmp.Compare(a.Order, b.Order)
}

type CounterTransition struct {
	Kind       TransitionKind `json:"kind"`
	Capacity   string         `json:"capacity,omitempty"   extensions:"x-nullable,x-omitempty"`
	PriorFinal string         `json:"priorFinal,omitempty" extensions:"x-nullable,x-omitempty"`
	NewStart   string         `json:"newStart,omitempty"   extensions:"x-nullable,x-omitempty"`
	// The quantities above use Unit. It remains fixed if the opening reading
	// is later corrected to use a different unit.
	Unit string `json:"unit"`
}

type UsageObservation struct {
	At         UsagePoint         `json:"at"`
	TripStart  *UsagePoint        `json:"tripStart,omitempty"  extensions:"x-nullable,x-omitempty"`
	RawValue   string             `json:"rawValue"`
	Unit       string             `json:"unit"`
	Transition *CounterTransition `json:"transition,omitempty" extensions:"x-nullable,x-omitempty"`
}

type UsageRecord struct {
	ID uuid.UUID
	UsageObservation
}

type UsageSample struct {
	ID          uuid.UUID
	Segment     uuid.UUID
	Date        string
	Normalized  string
	Known       string
	Lifetime    bool
	SegmentBase string
	// Continuity distinguishes runs of observations separated by an unknown
	// amount of usage. Forecasts only compare observations in the latest run.
	Continuity int
}

type UsageHistory struct {
	Samples   []UsageSample
	Mode      MeterMode
	Dimension Dimension
}

// ReplayUsage derives known usage from the confirmed records in chronological
// order. It is used for writes and reads so historical corrections and backfills
// are held to the same constraints as observations entered in order.
func ReplayUsage(dimension Dimension, mode MeterMode, priorKnown bool, initialSegment uuid.UUID, records []UsageRecord, today string) (UsageHistory, error) {
	history := UsageHistory{Mode: mode, Dimension: dimension, Samples: make([]UsageSample, 0, len(records))}
	ordered := slices.Clone(records)
	slices.SortFunc(ordered, func(a, b UsageRecord) int { return CompareUsagePoints(a.At, b.At) })

	known := new(big.Rat)
	base := new(big.Rat)
	var previous *big.Rat
	var lastPoint, lastTimedPoint UsagePoint
	segment := initialSegment
	lifetime := mode == Counter && priorKnown
	continuity := 0
	for _, record := range ordered {
		if err := record.At.Validate(today); err != nil {
			return UsageHistory{}, err
		}
		raw, err := NormalizeQuantity(record.RawValue, record.Unit, dimension)
		if err != nil {
			return UsageHistory{}, err
		}
		value, _ := new(big.Rat).SetString(raw)
		switch mode {
		case Trips:
			if err := validateTrip(record, lastPoint, today); err != nil {
				return UsageHistory{}, err
			}
			known.Add(known, value)
		case Counter:
			if record.TripStart != nil {
				return UsageHistory{}, fmt.Errorf("%w: counter observations cannot have a trip start", ErrUsageInput)
			}
			if record.At.Date == lastPoint.Date && record.At.Order == lastPoint.Order {
				return UsageHistory{}, fmt.Errorf("%w: another reading uses that date and order", ErrUsageInput)
			}
			if record.Transition != nil {
				if previous == nil {
					return UsageHistory{}, fmt.Errorf("%w: record a reading before opening a new counter segment", ErrUsageInput)
				}
				carry, start, complete, err := transitionUsage(dimension, *record.Transition, previous, value)
				if err != nil {
					return UsageHistory{}, err
				}
				known.Add(known, carry)
				base.Sub(known, start)
				segment = record.ID
				lifetime = lifetime && complete
				if !complete {
					continuity++
				}
			} else {
				if previous != nil && value.Cmp(previous) < 0 {
					return UsageHistory{}, fmt.Errorf("%w: a counter cannot decrease within a segment", ErrUsageInput)
				}
				if previous == nil && !priorKnown {
					base.Neg(value)
				}
			}
			known.Add(base, value)
		default:
			return UsageHistory{}, fmt.Errorf("%w: unknown meter mode", ErrUsageInput)
		}
		if record.TripStart != nil {
			if err := validateClock(&lastTimedPoint, *record.TripStart); err != nil {
				return UsageHistory{}, err
			}
		}
		if err := validateClock(&lastTimedPoint, record.At); err != nil {
			return UsageHistory{}, err
		}
		previous, lastPoint = value, record.At
		history.Samples = append(history.Samples, UsageSample{
			ID: record.ID, Segment: segment, Date: record.At.Date, Normalized: raw,
			Known: known.RatString(), Lifetime: lifetime, SegmentBase: base.RatString(), Continuity: continuity,
		})
	}
	return history, nil
}

func validateClock(last *UsagePoint, point UsagePoint) error {
	if last.Date == point.Date && last.Time != "" && point.Time != "" {
		if point.Time < last.Time || (point.Order == last.Order && point.Time != last.Time) {
			return fmt.Errorf("%w: local times disagree with the order on that date", ErrUsageInput)
		}
	}
	if point.Time != "" {
		*last = point
	}
	return nil
}

func validateTrip(record UsageRecord, last UsagePoint, today string) error {
	if record.Transition != nil || record.TripStart == nil {
		return fmt.Errorf("%w: enter a start and end for the trip", ErrUsageInput)
	}
	if err := record.TripStart.Validate(today); err != nil {
		return err
	}
	if CompareUsagePoints(*record.TripStart, record.At) >= 0 ||
		(last.Date != "" && CompareUsagePoints(*record.TripStart, last) < 0) {
		return fmt.Errorf("%w: trip periods must have a positive duration and cannot overlap", ErrUsageInput)
	}
	return nil
}

func transitionUsage(dimension Dimension, transition CounterTransition, previous, observed *big.Rat) (carry, start *big.Rat, complete bool, err error) {
	measure := func(value string) (*big.Rat, error) {
		exact, err := NormalizeQuantity(value, transition.Unit, dimension)
		if err != nil {
			return nil, err
		}
		normalized, _ := new(big.Rat).SetString(exact)
		return normalized, nil
	}
	if err := ValidateMeterUnit(dimension, transition.Unit); err != nil {
		return nil, nil, false, err
	}
	switch transition.Kind {
	case Rollover:
		capacity, err := measure(transition.Capacity)
		if err != nil {
			return nil, nil, false, err
		}
		if transition.PriorFinal != "" || transition.NewStart != "" ||
			capacity.Cmp(previous) <= 0 || capacity.Cmp(observed) <= 0 || observed.Cmp(previous) >= 0 {
			return nil, nil, false, fmt.Errorf("%w: confirm a single rollover at a capacity above both readings and a lower new reading", ErrUsageInput)
		}
		return capacity.Sub(capacity, previous), new(big.Rat), true, nil
	case Replacement:
		if transition.Capacity != "" {
			return nil, nil, false, fmt.Errorf("%w: a replacement does not use rollover capacity", ErrUsageInput)
		}
		carry, start := new(big.Rat), new(big.Rat).Set(observed)
		if transition.PriorFinal != "" {
			final, err := measure(transition.PriorFinal)
			if err != nil {
				return nil, nil, false, err
			}
			if final.Cmp(previous) < 0 {
				return nil, nil, false, fmt.Errorf("%w: the old counter's final reading cannot be below its last observation", ErrUsageInput)
			}
			carry.Sub(final, previous)
		}
		if transition.NewStart != "" {
			start, err = measure(transition.NewStart)
			if err != nil {
				return nil, nil, false, err
			}
			if start.Cmp(observed) > 0 {
				return nil, nil, false, fmt.Errorf("%w: the new counter's initial value cannot exceed its observed value", ErrUsageInput)
			}
		}
		return carry, start, transition.PriorFinal != "" && transition.NewStart != "", nil
	default:
		return nil, nil, false, fmt.Errorf("%w: choose replacement or rollover", ErrUsageInput)
	}
}
