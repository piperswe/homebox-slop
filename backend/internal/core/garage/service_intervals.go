package garage

import (
	"fmt"
	"math/big"

	"github.com/google/uuid"
)

type ServiceIntervalMode string

const (
	ServiceRolling ServiceIntervalMode = "rolling"
	ServiceOnce    ServiceIntervalMode = "once"
	ServiceFixed   ServiceIntervalMode = "fixed"
)

type ServiceIntervalLimit struct {
	Calendar *ServiceCalendarInterval `json:"calendar,omitempty"`
	Usage    *ServiceUsageLimit       `json:"usage,omitempty"`
	LeadDays int                      `json:"leadDays,omitempty"`
}

type ServiceIntervalRule struct {
	ID             uuid.UUID                `json:"id"`
	RevisionID     uuid.UUID                `json:"revisionId"`
	Target         ServiceTarget            `json:"target"`
	Mode           ServiceIntervalMode      `json:"mode"`
	Initial        *ServiceIntervalLimit    `json:"initial,omitempty"`
	Subsequent     ServiceIntervalLimit     `json:"subsequent"`
	Start          *ServiceStartingBaseline `json:"start,omitempty"`
	EligibleFrom   string                   `json:"eligibleFrom,omitempty"`
	FixedFirstSlot int                      `json:"fixedFirstSlot,omitempty"`
	FixedEarlyDays int                      `json:"fixedEarlyDays,omitempty"`
	FixedEarlyUse  string                   `json:"fixedEarlyUsage,omitempty"`
}

func (l ServiceIntervalLimit) validate() error {
	if l.Calendar == nil && l.Usage == nil {
		return fmt.Errorf("%w: provide a calendar or usage interval", ErrServiceInterval)
	}
	if l.LeadDays < 0 || l.LeadDays > 36600 || (l.Calendar == nil && l.LeadDays != 0) {
		return fmt.Errorf("%w: calendar lead requires a calendar interval", ErrServiceInterval)
	}
	if l.Calendar != nil {
		if err := l.Calendar.validate(); err != nil {
			return err
		}
	}
	if l.Usage != nil {
		_, _, err := l.Usage.quantities()
		return err
	}
	return nil
}

func (r ServiceIntervalRule) Validate() error {
	if r.ID == uuid.Nil || r.RevisionID == uuid.Nil || r.Target.Operation == "" || r.Target.Effect == "" {
		return fmt.Errorf("%w: rule revision and service target are required", ErrServiceInterval)
	}
	if r.Start != nil && r.Start.Phase != "" && r.Start.Phase != ServicePhaseInitial && r.Start.Phase != ServicePhaseSubsequent {
		return fmt.Errorf("%w: unsupported starting phase", ErrServiceInterval)
	}
	if r.EligibleFrom != "" {
		if _, err := parseScheduleDay(r.EligibleFrom); err != nil {
			return err
		}
	}
	if r.Initial != nil {
		if err := r.Initial.validate(); err != nil {
			return err
		}
	}
	switch r.Mode {
	case ServiceOnce:
		if r.Initial != nil {
			return fmt.Errorf("%w: one-time rules have a single interval", ErrServiceInterval)
		}
	case ServiceRolling:
	case ServiceFixed:
		if err := r.validateFixed(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: unsupported interval mode", ErrServiceInterval)
	}
	return r.Subsequent.validate()
}

type ServiceOccurrenceKey struct {
	RevisionID uuid.UUID `json:"revisionId"`
	AnchorID   uuid.UUID `json:"anchorId"`
	Slot       int       `json:"slot"`
	ContextID  uuid.UUID `json:"contextId,omitempty"`
	Phase      string    `json:"phase,omitempty"`
	Session    int       `json:"session,omitempty"`
}

type ServiceDecisionKind string

const (
	ServiceSnooze ServiceDecisionKind = "snooze"
	ServiceSkip   ServiceDecisionKind = "skip"
	ServiceClear  ServiceDecisionKind = "clear"
)

type ServiceOccurrenceDecision struct {
	Occurrence ServiceOccurrenceKey `json:"occurrence"`
	Kind       ServiceDecisionKind  `json:"kind"`
	Reason     string               `json:"reason,omitempty"`
	UntilDate  string               `json:"untilDate,omitempty"`
	// UntilUsage is a normalized observed meter total with the specified
	// continuity, independent of the rule's elapsed usage or any projection.
	UntilUsage *ServiceSnoozeUsage `json:"untilUsage,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServiceSnoozeUsage struct {
	MeterID    uuid.UUID `json:"meterId"`
	Quantity   string    `json:"quantity"`
	Continuity int       `json:"continuity"`
}

type ServiceIntervalInputs struct {
	Today       string
	Completions []ServiceCompletion
	Meters      map[uuid.UUID]ServiceMeterHistory
	Decisions   map[ServiceOccurrenceKey]ServiceOccurrenceDecision
	Suppression string
}

type ServiceIntervalProgress struct {
	RuleID      uuid.UUID                  `json:"ruleId"`
	Target      ServiceTarget              `json:"target"`
	Occurrence  ServiceOccurrenceKey       `json:"occurrence"`
	State       ScheduleState              `json:"state"`
	Reasons     []string                   `json:"reasons"`
	BaselineID  uuid.UUID                  `json:"baselineId,omitempty"`
	Baseline    *ServiceDateRange          `json:"baseline,omitempty"`
	Calendar    *ServiceCalendarProgress   `json:"calendar,omitempty"`
	Usage       *ServiceUsageProgress      `json:"usage,omitempty"`
	Decision    *ServiceOccurrenceDecision `json:"decision,omitempty"`
	Skipped     []ServiceOccurrenceKey     `json:"skipped,omitempty"`
	Missed      []ServiceSlotRange         `json:"missed,omitempty"`
	Suppression string                     `json:"suppression,omitempty"`
	Unresolved  bool                       `json:"unresolved"`
}

func EvaluateServiceInterval(rule ServiceIntervalRule, input ServiceIntervalInputs) (ServiceIntervalProgress, error) {
	if _, err := parseScheduleDay(input.Today); err != nil {
		return ServiceIntervalProgress{}, err
	}
	if err := rule.Validate(); err != nil {
		return ServiceIntervalProgress{}, err
	}
	if rule.Mode == ServiceFixed {
		return evaluateFixedInterval(rule, input)
	}
	return evaluateRollingInterval(rule, input)
}

func newServiceIntervalProgress(rule ServiceIntervalRule, baseline intervalBaseline, suppression string) ServiceIntervalProgress {
	result := ServiceIntervalProgress{
		RuleID: rule.ID, Target: rule.Target, BaselineID: baseline.id, Suppression: suppression, Reasons: []string{},
		Occurrence: ServiceOccurrenceKey{RevisionID: rule.RevisionID, AnchorID: baseline.id, Slot: 1},
	}
	if baseline.point.Dates.Earliest != "" {
		result.Baseline = &baseline.point.Dates
	}
	return result
}

func evaluateRollingInterval(rule ServiceIntervalRule, input ServiceIntervalInputs) (ServiceIntervalProgress, error) {
	baseline, err := latestIntervalBaseline(rule.Target, rule.Start, input, rule.EligibleFrom)
	if err != nil {
		return ServiceIntervalProgress{}, err
	}
	result := newServiceIntervalProgress(rule, baseline, input.Suppression)
	switch {
	case baseline.unresolved:
		result.reviewUndeterminedInterval("uncertain_service_chronology", input)
		return result, nil
	case rule.Mode == ServiceOnce && baseline.completed:
		result.State = ScheduleCompleted
		return result, nil
	case rule.Mode == ServiceOnce && baseline.phase != ServicePhaseInitial:
		result.reviewUndeterminedInterval("unknown_initial_service", input)
		return result, nil
	case rule.Initial != nil && baseline.phase == "":
		result.reviewUndeterminedInterval("unknown_service_interval_phase", input)
		return result, nil
	}
	advanceServiceSkips(&result, input.Decisions, rule.Mode == ServiceRolling)
	first := rule.Subsequent
	if rule.Initial != nil && baseline.phase == ServicePhaseInitial {
		first = *rule.Initial
	}
	limit, err := plannedIntervalLimits(first, rule.Subsequent, result.Occurrence.Slot)
	if err != nil {
		return ServiceIntervalProgress{}, err
	}
	if err := evaluateIntervalLimits(&result, input, baseline, baseline.point.Dates, limit, false); err != nil {
		return ServiceIntervalProgress{}, err
	}
	result.applyDecision(input)
	return result, nil
}

func advanceServiceSkips(result *ServiceIntervalProgress, decisions map[ServiceOccurrenceKey]ServiceOccurrenceDecision, recurring bool) {
	if !recurring {
		return
	}
	for decisions[result.Occurrence].Kind == ServiceSkip {
		result.Skipped = append(result.Skipped, result.Occurrence)
		result.Occurrence.Slot++
	}
}

func evaluateIntervalLimits(result *ServiceIntervalProgress, input ServiceIntervalInputs, baseline intervalBaseline, dateAnchor ServiceDateRange, limit plannedInterval, fixed bool) error {
	if limit.calendar != (ServiceCalendarInterval{}) {
		calendar, err := evaluateCalendar(input.Today, baseline.point.Dates, dateAnchor, limit.calendar, limit.leadDays)
		if err != nil {
			return err
		}
		result.Calendar = &calendar
		result.accept(calendar.State, calendar.Reason)
	}
	if limit.usage == nil {
		return nil
	}
	return evaluateRuleUsage(result, input, baseline, *limit.usage, limit.threshold, limit.leadUsage, fixed)
}

func evaluateRuleUsage(result *ServiceIntervalProgress, input ServiceIntervalInputs, baseline intervalBaseline, limit ServiceUsageLimit, threshold, lead *big.Rat, fixed bool) error {
	history := input.Meters[limit.MeterID]
	elapsed, err := usageSinceService(input.Today, baseline, limit.MeterID, history)
	if err != nil {
		return err
	}
	actual := elapsed
	if fixed {
		actual, err = lifetimeMeterUse(input.Today, history)
		if err != nil {
			return err
		}
	}
	annualRate := history.AnnualRate
	if input.Suppression != "" {
		annualRate = ""
	}
	usage, err := evaluateUsage(input.Today, limit, threshold, lead, actual, elapsed, annualRate)
	if err != nil {
		return err
	}
	result.Usage = &usage
	result.accept(usage.State, usage.Reason)
	return nil
}

func (r *ServiceIntervalProgress) review(reason string) {
	r.accept(ScheduleReview, reason)
}

const serviceIntervalReviewPhase = "interval_review"

func (r *ServiceIntervalProgress) reviewUndeterminedInterval(reason string, input ServiceIntervalInputs) {
	// With no confirmed slot, decisions apply to this review occurrence.
	// An interval established by later evidence gets its usual slot identity.
	r.Occurrence.Phase = serviceIntervalReviewPhase
	r.review(reason)
	r.applyDecision(input)
}

func (r *ServiceIntervalProgress) accept(state ScheduleState, reason string) {
	if urgency(state) > urgency(r.State) || r.State == "" {
		r.State = state
	}
	if state == ScheduleReview {
		r.Unresolved = true
	}
	if reason != "" {
		r.Reasons = append(r.Reasons, reason)
	}
}

func urgency(state ScheduleState) int {
	switch state {
	case ScheduleOverdue:
		return 4
	case ScheduleDue:
		return 3
	case ScheduleDueSoon:
		return 2
	case ScheduleReview:
		return 1
	default:
		return 0
	}
}

func (r *ServiceIntervalProgress) applyDecision(input ServiceIntervalInputs) {
	decision := input.Decisions[r.Occurrence]
	switch decision.Kind {
	case ServiceSkip:
		r.Decision = &decision
	case ServiceSnooze:
		if !snoozeExpired(decision, input) {
			r.Decision = &decision
		}
	case ServiceClear:
		r.Decision = nil
	}
}

func snoozeExpired(decision ServiceOccurrenceDecision, input ServiceIntervalInputs) bool {
	if decision.UntilDate != "" && input.Today >= decision.UntilDate {
		return true
	}
	if decision.UntilUsage == nil {
		return false
	}
	until := decision.UntilUsage
	samples := input.Meters[until.MeterID].asOf(input.Today)
	if len(samples) == 0 {
		return false
	}
	latest := samples[len(samples)-1]
	if latest.Continuity != until.Continuity {
		return false
	}
	threshold, err := exactIntervalQuantity(until.Quantity)
	if err != nil {
		return false
	}
	observed, err := exactIntervalQuantity(latest.Known)
	return err == nil && observed.Cmp(threshold) >= 0
}

type plannedInterval struct {
	calendar             ServiceCalendarInterval
	leadDays             int
	usage                *ServiceUsageLimit
	threshold, leadUsage *big.Rat
}

func plannedIntervalLimits(first, next ServiceIntervalLimit, slot int) (plannedInterval, error) {
	limit, repeat := next, slot-1
	if slot == 1 {
		limit, repeat = first, 1
	}
	out := plannedInterval{leadDays: limit.LeadDays, usage: limit.Usage}
	if limit.Calendar != nil {
		var initial ServiceCalendarInterval
		if slot > 1 && first.Calendar != nil {
			initial = *first.Calendar
		}
		span, err := repeatCalendarInterval(*limit.Calendar, repeat, initial)
		if err != nil {
			return plannedInterval{}, err
		}
		out.calendar = span
	}
	if limit.Usage != nil {
		amount, lead, err := limit.Usage.quantities()
		if err != nil {
			return plannedInterval{}, err
		}
		out.threshold, out.leadUsage = amount.Mul(amount, big.NewRat(int64(repeat), 1)), lead
		if slot > 1 && first.Usage != nil && first.Usage.MeterID == limit.Usage.MeterID {
			amount, _, err := first.Usage.quantities()
			if err != nil {
				return plannedInterval{}, err
			}
			out.threshold.Add(out.threshold, amount)
		}
	}
	return out, nil
}
