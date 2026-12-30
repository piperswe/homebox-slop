package garage

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

type ServicePlanBasis string

const (
	ServicePlanManufacturer ServicePlanBasis = "manufacturer"
	ServicePlanPreventive   ServicePlanBasis = "preventive"
	ServicePlanTrack        ServicePlanBasis = "track"
)

type ServicePlanSchedule struct {
	ID      uuid.UUID        `json:"id"`
	Name    string           `json:"name"`
	Basis   ServicePlanBasis `json:"basis"`
	Enabled bool             `json:"enabled"`
	From    string           `json:"from,omitempty"`
	Through string           `json:"through,omitempty"`
}

func (p ServicePlanSchedule) Validate() error {
	if p.ID == uuid.Nil || !ServiceText(p.Name, 200, true) {
		return fmt.Errorf("%w: provide a plan name and identity", ErrServiceInterval)
	}
	switch p.Basis {
	case ServicePlanManufacturer, ServicePlanPreventive, ServicePlanTrack:
	default:
		return fmt.Errorf("%w: unsupported service plan basis", ErrServiceInterval)
	}
	for _, bound := range []string{p.From, p.Through} {
		if bound != "" {
			if _, err := parseScheduleDay(bound); err != nil {
				return err
			}
		}
	}
	if p.Through != "" && p.From > p.Through {
		return fmt.Errorf("%w: plan starts after it ends", ErrServiceInterval)
	}
	return nil
}

func (p ServicePlanSchedule) Suppression(today string) string {
	switch {
	case !p.Enabled:
		return "plan_paused"
	case today < p.From || (p.Through != "" && today > p.Through):
		return "outside_plan_dates"
	default:
		return ""
	}
}

type ServiceBaselineSource struct {
	RecordID     uuid.UUID `json:"recordId"`
	Kind         string    `json:"kind"`
	Title        string    `json:"title"`
	Label        string    `json:"label"`
	DisplayLabel string    `json:"displayLabel,omitempty" extensions:"x-nullable,x-omitempty"`
	LabelVariant string    `json:"labelVariant,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServicePlanProgress struct {
	PlanID              uuid.UUID `json:"planId"`
	PlanName            string    `json:"planName"`
	RuleName            string    `json:"ruleName"`
	ApplicabilityReview bool      `json:"applicabilityReview,omitempty"`
	ServiceIntervalProgress
	BaselineSource     *ServiceBaselineSource       `json:"baselineSource,omitempty"     extensions:"x-nullable,x-omitempty"`
	Window             *ServiceDateRange            `json:"window,omitempty"`
	CompletionToday    *string                      `json:"completionToday,omitempty"    extensions:"x-nullable,x-omitempty"`
	CompletionID       uuid.UUID                    `json:"completionId,omitempty"`
	ChecklistLinkID    uuid.UUID                    `json:"checklistLinkId,omitempty"`
	Condition          *ServiceConditionObservation `json:"condition,omitempty"`
	ConditionAge       *ServiceDayRange             `json:"conditionAgeDays,omitempty"`
	ConditionThreshold string                       `json:"conditionThreshold,omitempty"`
	ConditionUnit      string                       `json:"conditionUnit,omitempty"`
}

type ServiceUpcomingGroup struct {
	Target      ServiceTarget         `json:"target"`
	ContextID   uuid.UUID             `json:"contextId,omitempty"`
	Phase       string                `json:"phase,omitempty"`
	Session     int                   `json:"session,omitempty"`
	State       ScheduleState         `json:"state"`
	EarliestDue string                `json:"earliestDue,omitempty"`
	Actionable  bool                  `json:"actionable"`
	Reasons     []ServicePlanProgress `json:"reasons"`
}

type serviceUpcomingKey struct {
	target  ServiceTarget
	context uuid.UUID
	phase   string
	session int
}

// UpcomingService groups the same work without merging independent decisions.
// The date is a confirmed calendar deadline; projections stay on their reason.
func UpcomingService(current []ServicePlanProgress) []ServiceUpcomingGroup {
	byWork := map[serviceUpcomingKey]int{}
	groups := []ServiceUpcomingGroup{}
	for _, reason := range current {
		if reason.Suppression != "" || reason.State == ScheduleCancelled || reason.State == ScheduleCompleted || reason.State == ScheduleWaiting ||
			(reason.Decision != nil && reason.Decision.Kind == ServiceSkip) {
			continue
		}
		phase := reason.Occurrence.Phase
		if phase == serviceIntervalReviewPhase {
			phase = ""
		}
		key := serviceUpcomingKey{target: reason.Target, context: reason.Occurrence.ContextID, phase: phase, session: reason.Occurrence.Session}
		index, ok := byWork[key]
		if !ok {
			index = len(groups)
			byWork[key] = index
			groups = append(groups, ServiceUpcomingGroup{Target: key.target, ContextID: key.context, Phase: key.phase, Session: key.session})
		}
		group := &groups[index]
		group.Reasons = append(group.Reasons, reason)
		if reason.Decision == nil {
			group.addActiveReason(reason)
		}
	}
	for index := range groups {
		group := &groups[index]
		slices.SortStableFunc(group.Reasons, func(a, b ServicePlanProgress) int {
			if order := cmp.Compare(urgency(b.State), urgency(a.State)); order != 0 {
				return order
			}
			return compareDue(a.confirmedDue(), b.confirmedDue())
		})
		if group.State != "" {
			continue
		}
		for _, reason := range group.Reasons {
			if group.State == "" || urgency(reason.State) > urgency(group.State) ||
				(urgency(reason.State) == urgency(group.State) && reason.State < group.State) {
				group.State = reason.State
			}
		}
	}
	slices.SortStableFunc(groups, func(a, b ServiceUpcomingGroup) int {
		if a.Actionable != b.Actionable {
			if a.Actionable {
				return -1
			}
			return 1
		}
		if order := cmp.Compare(urgency(b.State), urgency(a.State)); order != 0 {
			return order
		}
		return compareDue(a.EarliestDue, b.EarliestDue)
	})
	return groups
}

// compareDue puts the earliest date first and what has no date last.
func compareDue(a, b string) int {
	if (a == "") != (b == "") {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// confirmedDue is the calendar deadline of a service, or empty if it has none.
func (p ServicePlanProgress) confirmedDue() string {
	if p.Window != nil {
		return p.Window.Latest
	}
	if p.Calendar != nil && p.Calendar.Due != nil && p.Calendar.Due.exact() {
		return p.Calendar.Due.Earliest
	}
	return ""
}

func (g *ServiceUpcomingGroup) addActiveReason(reason ServicePlanProgress) {
	if urgency(reason.State) > urgency(g.State) || g.State == "" {
		g.State = reason.State
	}
	g.Actionable = g.Actionable || reason.ApplicabilityReview || urgency(reason.State) >= urgency(ScheduleDueSoon)
	if due := reason.confirmedDue(); due != "" && (g.EarliestDue == "" || due < g.EarliestDue) {
		g.EarliestDue = due
	}
}
