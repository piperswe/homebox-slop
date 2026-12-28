package garage

import (
	"cmp"
	"fmt"
	"math/big"
	"strings"

	"github.com/google/uuid"
)

type ServiceConditionComparison string

const (
	ServiceConditionMinimum   ServiceConditionComparison = "at_or_below"
	ServiceConditionMaximum   ServiceConditionComparison = "at_or_above"
	ServiceConditionIndicator ServiceConditionComparison = "reported_due"
)

type ServiceConditionRule struct {
	ID         uuid.UUID                  `json:"id"`
	RevisionID uuid.UUID                  `json:"revisionId"`
	Target     ServiceTarget              `json:"target"`
	Signal     string                     `json:"signal"`
	Comparison ServiceConditionComparison `json:"comparison"`
	Threshold  string                     `json:"threshold,omitempty"`
	Unit       string                     `json:"unit,omitempty"`
}

type ServiceConditionObservation struct {
	ID                 uuid.UUID     `json:"id"`
	Target             ServiceTarget `json:"target"`
	Signal             string        `json:"signal"`
	At                 ServicePoint  `json:"at"`
	Value              string        `json:"value,omitempty"`
	Unit               string        `json:"unit,omitempty"`
	Method             string        `json:"method,omitempty"`
	Source             string        `json:"source,omitempty"`
	IndicatedDue       bool          `json:"indicatedDue"`
	AfterService       bool          `json:"afterService"`
	Verified           bool          `json:"verified"`
	WheelMeasurementID *uuid.UUID    `json:"wheelMeasurementId,omitempty" extensions:"x-nullable,x-omitempty"`
	WheelVisitID       *uuid.UUID    `json:"wheelVisitId,omitempty"       extensions:"x-nullable,x-omitempty"`
	ComparisonValue    string        `json:"-"`
	ComparisonUnit     string        `json:"-"`
}

type ServiceConditionProgress struct {
	ServiceIntervalProgress
	Observation *ServiceConditionObservation `json:"observation,omitempty"`
	Age         *ServiceDayRange             `json:"measurementAgeDays,omitempty"`
	Threshold   string                       `json:"conditionThreshold,omitempty"`
	Unit        string                       `json:"conditionUnit,omitempty"`
}

func (r ServiceConditionRule) Validate() error {
	if r.ID == uuid.Nil || r.RevisionID == uuid.Nil || r.Target.Operation == "" || r.Target.Effect == "" || strings.TrimSpace(r.Signal) == "" {
		return fmt.Errorf("%w: condition rule requires a revision, target and signal", ErrServiceInterval)
	}
	switch r.Comparison {
	case ServiceConditionIndicator:
		if r.Threshold != "" || r.Unit != "" {
			return fmt.Errorf("%w: an indicator does not have a numeric threshold", ErrServiceInterval)
		}
	case ServiceConditionMinimum, ServiceConditionMaximum:
		if !entryDecimal.MatchString(r.Threshold) || strings.TrimSpace(r.Unit) == "" {
			return fmt.Errorf("%w: use a decimal threshold with a measurement unit", ErrServiceInterval)
		}
	default:
		return fmt.Errorf("%w: unsupported condition comparison", ErrServiceInterval)
	}
	return nil
}

func EvaluateServiceCondition(rule ServiceConditionRule, input ServiceIntervalInputs, observations []ServiceConditionObservation) (ServiceConditionProgress, error) {
	if _, err := parseScheduleDay(input.Today); err != nil {
		return ServiceConditionProgress{}, err
	}
	if err := rule.Validate(); err != nil {
		return ServiceConditionProgress{}, err
	}
	baseline, err := latestIntervalBaseline(rule.Target, nil, input, "")
	if err != nil {
		return ServiceConditionProgress{}, err
	}
	result := ServiceConditionProgress{
		ServiceIntervalProgress: newServiceIntervalProgress(ServiceIntervalRule{ID: rule.ID, RevisionID: rule.RevisionID, Target: rule.Target}, baseline, input.Suppression),
		Threshold:               rule.Threshold, Unit: rule.Unit,
	}
	if baseline.unresolved {
		result.review("uncertain_service_chronology")
		result.applyDecision(input)
		return result, nil
	}
	latest, ambiguous, err := latestConditionObservation(rule, input.Today, baseline, observations)
	if err != nil {
		return ServiceConditionProgress{}, err
	}
	switch {
	case ambiguous:
		result.review("uncertain_measurement_chronology")
	case latest == nil:
		result.review("unmeasured_condition")
	default:
		result.Observation = latest
		result.Occurrence.ContextID = latest.ID
		result.Occurrence.Phase = "condition"
		result.Age = &ServiceDayRange{
			Minimum: calendarDays(latest.At.Dates.Latest, input.Today), Maximum: calendarDays(latest.At.Dates.Earliest, input.Today),
		}
		state, reason := conditionState(rule, *latest)
		result.accept(state, reason)
	}
	result.applyDecision(input)
	return result, nil
}

func latestConditionObservation(rule ServiceConditionRule, today string, baseline intervalBaseline, observations []ServiceConditionObservation) (*ServiceConditionObservation, bool, error) {
	candidates := []ServiceConditionObservation{}
	var latest *ServiceConditionObservation
	for _, obs := range observations {
		// An inspection contributes observations, but only the specified
		// operation and effect can retire measurements.
		if obs.Target.RoleID != rule.Target.RoleID || obs.Signal != rule.Signal || obs.ID == uuid.Nil {
			continue
		}
		if err := obs.At.validate(); err != nil {
			return nil, false, err
		}
		if obs.At.Dates.Earliest > today || !conditionCouldFollow(obs, baseline) {
			continue
		}
		candidates = append(candidates, obs)
		if latest == nil || observationSortsLater(obs, *latest) {
			latest = &obs
		}
	}
	if latest == nil {
		return nil, false, nil
	}
	if !latest.Verified || latest.At.Dates.Earliest == "" || latest.At.Dates.Latest > today || !conditionDefinitelyFollows(*latest, baseline) {
		return nil, true, nil
	}
	for _, candidate := range candidates {
		if candidate.ID == latest.ID {
			continue
		}
		if order, known := compareConditionObservations(latest.At, candidate.At); !known || order <= 0 {
			return nil, true, nil
		}
	}
	return latest, false, nil
}

func observationSortsLater(a, b ServiceConditionObservation) bool {
	if order, known := compareConditionObservations(a.At, b.At); known {
		return order > 0
	}
	return a.At.Dates.Earliest > b.At.Dates.Earliest
}

// Compare measurements separately from service completions. One visit is one
// completion point (the AfterService flag determines which reports follow
// it), but measurements within that visit can have explicit distinct order.
func compareConditionObservations(a, b ServicePoint) (int, bool) {
	if a.Visit == uuid.Nil || a.Visit != b.Visit {
		return compareServicePoints(a, b)
	}
	// A shared visit alone does not order two measurements. Require the same
	// exact date and positive comparable order. A contradictory local time is
	// not permission to choose either measurement as the newer one.
	if !a.Dates.exact() || a.Dates != b.Dates || a.Order <= 0 || b.Order <= 0 || a.OrderMeter != b.OrderMeter {
		return 0, false
	}
	order := cmp.Compare(a.Order, b.Order)
	if a.LocalTime != "" && b.LocalTime != "" {
		if timeOrder := cmp.Compare(a.LocalTime, b.LocalTime); timeOrder != 0 && timeOrder != order {
			return 0, false
		}
	}
	return order, true
}

func conditionCouldFollow(observation ServiceConditionObservation, baseline intervalBaseline) bool {
	if baseline.id == uuid.Nil {
		return true
	}
	order, known := compareServicePoints(observation.At, baseline.point)
	return !known || order > 0 || (order == 0 && observation.AfterService)
}

func conditionDefinitelyFollows(observation ServiceConditionObservation, baseline intervalBaseline) bool {
	if baseline.id == uuid.Nil {
		return true
	}
	order, known := compareServicePoints(observation.At, baseline.point)
	return known && (order > 0 || (order == 0 && observation.AfterService))
}

func conditionState(rule ServiceConditionRule, observation ServiceConditionObservation) (ScheduleState, string) {
	if rule.Comparison == ServiceConditionIndicator {
		if observation.IndicatedDue {
			return ScheduleDue, "condition_reported_due"
		}
		return ScheduleUpcoming, ""
	}
	unit := observation.Unit
	var value *big.Rat
	if observation.WheelMeasurementID != nil {
		unit = observation.ComparisonUnit
		value, _ = new(big.Rat).SetString(observation.ComparisonValue)
	} else if entryDecimal.MatchString(observation.Value) {
		value, _ = exactIntervalQuantity(observation.Value)
	}
	if unit != rule.Unit || value == nil {
		return ScheduleReview, "incompatible_condition_measurement"
	}
	threshold, _ := exactIntervalQuantity(rule.Threshold)
	order := value.Cmp(threshold)
	if rule.Comparison == ServiceConditionMinimum {
		order = -order
	}
	switch {
	case order > 0:
		return ScheduleOverdue, "condition_threshold_exceeded"
	case order == 0:
		return ScheduleDue, "condition_threshold_reached"
	default:
		return ScheduleUpcoming, ""
	}
}
