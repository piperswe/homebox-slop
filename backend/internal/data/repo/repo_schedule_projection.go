package repo

import (
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func (d scheduleData) snapshot(item *ent.Entity, collection *ent.Group, today string, now time.Time, paused bool) (ServiceScheduleSnapshot, error) {
	return d.projectSnapshot(item, collection, today, now, paused, true)
}

func (d scheduleData) projectSnapshot(item *ent.Entity, collection *ent.Group, today string, now time.Time, paused, checkApplicability bool) (ServiceScheduleSnapshot, error) {
	lifecycle := itemLifecycle(item)
	out := ServiceScheduleSnapshot{
		GroupID: collection.ID, ItemID: item.ID, Enabled: collection.GarageEnabled, Lifecycle: lifecycle,
		Today: today, TimeZone: collection.GarageTimeZone, CanWrite: collection.GarageEnabled && !paused && lifecycle == garage.Active,
		Plans: []SchedulePlanView{}, Statuses: []garage.ServicePlanProgress{}, Contexts: []ScheduleContextView{}, Conditions: []ScheduleConditionView{},
	}
	for _, row := range d.contexts[item.ID] {
		out.Contexts = append(out.Contexts, scheduleContextView(row))
	}
	if d.limited[item.ID] {
		out.ProjectionLimited = true
		out.Upcoming = []garage.ServiceUpcomingGroup{}
		for _, plan := range d.plans[item.ID] {
			out.Plans = append(out.Plans, SchedulePlanView{ID: plan.ID, Revision: plan.Revision, SchedulePlanSettings: planSettingsFromRow(plan), Rules: []ScheduleRuleView{}})
		}
		conditions := d.conditions[item.ID]
		for _, row := range conditions[:min(len(conditions), recoveryConditionPage)] {
			out.Conditions = append(out.Conditions, scheduleConditionView(row))
		}
		return out, nil
	}
	observations := make(map[scheduleConditionKey][]garage.ServiceConditionObservation)
	for _, row := range d.conditions[item.ID] {
		view := scheduleConditionView(row)
		out.Conditions = append(out.Conditions, view)
		condition := scheduleConditionEvidence(row, view)
		key := scheduleConditionKey{role: condition.Target.RoleID, signal: condition.Signal}
		observations[key] = append(observations[key], condition)
	}
	input := garage.ServiceIntervalInputs{Today: today, Completions: d.byItem[item.ID], Meters: d.meters, Decisions: d.decisions}
	for _, plan := range d.plans[item.ID] {
		view := SchedulePlanView{ID: plan.ID, Revision: plan.Revision, SchedulePlanSettings: planSettingsFromRow(plan), Rules: []ScheduleRuleView{}}
		for _, rule := range plan.Edges.Rules {
			row := d.revisions[rule.ID]
			if row == nil {
				return ServiceScheduleSnapshot{}, garage.ErrServiceInterval
			}
			definition := scheduleDefinitionFromRow(row)
			revision, err := scheduleRuleView(rule, row, definition)
			if err != nil {
				return ServiceScheduleSnapshot{}, err
			}
			view.Rules = append(view.Rules, revision)
			input.Suppression = scheduleSuppression(out, view, revision, paused)
			if checkApplicability && input.Suppression == "" {
				if reason := d.catalog[item.ID].reviewReason(item, plan, catalogSource(row), revision.CatalogSource); reason != "" {
					out.Statuses = append(out.Statuses, garage.ServicePlanProgress{PlanID: plan.ID, PlanName: plan.Name, RuleName: row.Name,
						ApplicabilityReview: true, ServiceIntervalProgress: garage.ServiceIntervalProgress{RuleID: rule.ID, Target: definition.Target,
							State: garage.ScheduleReview, Reasons: []string{reason}, Occurrence: garage.ServiceOccurrenceKey{RevisionID: row.ID}}})
					continue
				}
			}
			key := scheduleConditionKey{role: definition.Target.RoleID, signal: definition.ConditionSignal}
			statuses, err := d.evaluateRule(input, plan, rule, row, definition, observations[key], now)
			if err != nil {
				return ServiceScheduleSnapshot{}, err
			}
			for index := range statuses {
				statuses[index].PlanName, statuses[index].RuleName = plan.Name, row.Name
				statuses[index].BaselineSource = scheduleBaselineSource(d.baselineLines[statuses[index].BaselineID])
			}
			out.Statuses = append(out.Statuses, statuses...)
		}
		out.Plans = append(out.Plans, view)
	}
	out.Upcoming = garage.UpcomingService(out.Statuses)
	return out, nil
}

func scheduleConditionEvidence(row *ent.ScheduleConditionReport, view ScheduleConditionView) garage.ServiceConditionObservation {
	condition := view.observation()
	if visit := row.Edges.Visit; visit != nil && (visit.Edges.Entry == nil || types.DateFromDBTime(visit.Edges.Entry.Date).String() != row.Date) {
		// A visit edit can invalidate ordering without changing the observation.
		condition.At.Visit, condition.AfterService = uuid.Nil, false
	}
	return condition
}

type scheduleConditionKey struct {
	role   uuid.UUID
	signal string
}

func scheduleSuppression(item ServiceScheduleSnapshot, plan SchedulePlanView, rule ScheduleRuleView, paused bool) string {
	switch {
	case !item.Enabled:
		return "garage_disabled"
	case item.Lifecycle != garage.Active:
		return string(item.Lifecycle)
	case paused:
		return "writes_paused"
	case rule.Retired:
		return "rule_retired"
	case !rule.Confirmed:
		return "interval_needs_confirmation"
	case (rule.Mode == scheduleConditionMode || rule.Mode == string(garage.ServiceRolling) ||
		rule.Mode == string(garage.ServiceOnce) || rule.Mode == string(garage.ServiceFixed)) &&
		rule.EffectiveFrom != "" && item.Today < rule.EffectiveFrom:
		return "outside_rule_dates"
	default:
		return plan.schedule(plan.ID).Suppression(item.Today)
	}
}

func (d scheduleData) evaluateRule(input garage.ServiceIntervalInputs, plan *ent.SchedulePlan, rule *ent.ScheduleRule, row *ent.ScheduleRuleRevision, def ScheduleRuleDefinition, observations []garage.ServiceConditionObservation, now time.Time) ([]garage.ServicePlanProgress, error) {
	storage := currentScheduleStorage(d.contexts[plan.EntityID], input.Today)
	if input.Suppression == "" && storage != nil && def.RidingOnly {
		input.Suppression = "in_storage"
	}
	switch row.Mode {
	case string(garage.ServiceRolling), string(garage.ServiceOnce), string(garage.ServiceFixed):
		status, err := garage.EvaluateServiceInterval(def.interval(rule.ID, row.ID, plan.SevereDuty, row.FixedFirstSlot), input)
		return []garage.ServicePlanProgress{{PlanID: plan.ID, ServiceIntervalProgress: status}}, err
	case scheduleConditionMode:
		condition := def.condition(rule.ID, row.ID)
		wheels, err := d.wheels[plan.EntityID].projectCondition(plan.EntityID, row.Edges.Role, condition)
		if err != nil {
			return nil, err
		}
		status, err := garage.EvaluateServiceCondition(condition, input, slices.Concat(observations, wheels))
		return []garage.ServicePlanProgress{{
			PlanID: plan.ID, ServiceIntervalProgress: status.ServiceIntervalProgress, Condition: status.Observation,
			ConditionAge: status.Age, ConditionThreshold: status.Threshold, ConditionUnit: status.Unit,
		}}, err
	default:
		return d.evaluateScheduleTasks(input, plan, rule, row, def, storage, now)
	}
}

func currentScheduleStorage(contexts []*ent.ScheduleContext, today string) *garage.ServiceStoragePeriod {
	for _, c := range contexts {
		if c.Kind != scheduleStorage || c.Cancelled {
			continue
		}
		period := garage.ServiceStoragePeriod{ID: c.ID, From: c.Date, Return: c.FinishDate}
		if period.Contains(today) {
			return &period
		}
	}
	return nil
}

func (d scheduleData) evaluateScheduleTasks(input garage.ServiceIntervalInputs, plan *ent.SchedulePlan, rule *ent.ScheduleRule, row *ent.ScheduleRuleRevision, def ScheduleRuleDefinition, storage *garage.ServiceStoragePeriod, now time.Time) ([]garage.ServicePlanProgress, error) {
	phase := garage.ServiceTaskPhase(row.Mode)
	var statuses []garage.ServicePlanProgress
	contexts := d.contexts[plan.EntityID]
	cancelled := make(map[uuid.UUID]bool, len(contexts))
	for _, c := range contexts {
		cancelled[c.ID] = c.Cancelled
	}
	for _, c := range contexts {
		if !scheduleTaskUsesContext(phase, c.Kind) {
			continue
		}
		first, last := 0, 0
		if phase == garage.ServiceEventPreSession {
			first, last = 1, c.SessionCount
		}
		for session := first; session <= last; session++ {
			if c.Date < def.EffectiveFrom && d.finish[scheduleTaskKey(row.ID, c.ID, row.Mode, session)] == nil {
				continue
			}
			taskInput := input
			occurrence := garage.ServiceOccurrenceKey{ContextID: c.ID, Phase: row.Mode}
			taskDay, err := scheduleOccurrenceDay([]*ent.ScheduleContext{c}, occurrence, input.Today, now)
			if err != nil {
				return nil, err
			}
			if taskInput.Suppression == "" && def.EffectiveFrom != "" && taskDay < def.EffectiveFrom {
				taskInput.Suppression = "outside_rule_dates"
			}
			// Storage follows the collection day, even when an event's checklist uses its own local day.
			if storage != nil && (phase == garage.ServiceEventPreSession || phase == garage.ServicePreRide) && taskInput.Suppression == "" {
				taskInput.Suppression = "in_storage"
			}
			task := def.task(rule.ID, row.ID, session)
			status, err := d.evaluateTask(taskInput, task, c, cancelled[optionalScheduleID(c.SeriesID)], now)
			if err != nil {
				return nil, err
			}
			statuses = append(statuses, garage.ServicePlanProgress{
				PlanID: plan.ID, ServiceIntervalProgress: status.ServiceIntervalProgress, Window: status.Window, CompletionToday: &taskDay,
				CompletionID: status.CompletionID, ChecklistLinkID: status.ChecklistLinkID,
			})
		}
	}
	return statuses, nil
}

func scheduleTaskUsesContext(phase garage.ServiceTaskPhase, kind string) bool {
	switch phase {
	case garage.ServicePreRide:
		return kind == scheduleRide
	case garage.ServiceStoragePrep, garage.ServiceStorageReturn:
		return kind == scheduleStorage
	case garage.ServiceEventPreparation, garage.ServiceEventPreSession, garage.ServiceEventPost:
		return kind == scheduleTrack
	default:
		return false
	}
}

func scheduleTaskKey(revisionID, contextID uuid.UUID, phase string, session int) garage.ServiceOccurrenceKey {
	return garage.ServiceOccurrenceKey{RevisionID: revisionID, ContextID: contextID, Slot: 1, Phase: phase, Session: session}
}

func (d scheduleData) evaluateTask(input garage.ServiceIntervalInputs, task garage.ServiceContextTask, row *ent.ScheduleContext, seriesCancelled bool, now time.Time) (garage.ServiceTaskProgress, error) {
	key := scheduleTaskKey(task.RevisionID, row.ID, string(task.Phase), task.Session)
	var evidence *garage.ServiceTaskCompletion
	done := d.finish[key]
	if done != nil {
		evidence = &garage.ServiceTaskCompletion{Occurrence: key, Service: d.byLine[done.LineID],
			Window: garage.ServiceDateRange{Earliest: done.WindowFrom, Latest: done.WindowThrough}}
	}
	status, err := projectScheduleTask(input, task, row, seriesCancelled, evidence, now)
	if err != nil {
		return status, err
	}
	if row.Cancelled && row.Kind != scheduleTrack && status.State != garage.ScheduleCompleted {
		status.State, status.Reasons = garage.ScheduleCancelled, []string{}
		status.Window, status.Decision = nil, nil
	}
	if done != nil {
		status.ChecklistLinkID = done.ID
	}
	return status, nil
}

func projectScheduleTask(input garage.ServiceIntervalInputs, task garage.ServiceContextTask, row *ent.ScheduleContext, seriesCancelled bool, evidence *garage.ServiceTaskCompletion, now time.Time) (garage.ServiceTaskProgress, error) {
	switch row.Kind {
	case scheduleRide:
		today, err := serviceDay(row.TimeZone, now)
		if err != nil {
			return garage.ServiceTaskProgress{}, err
		}
		input.Today = today
		session := garage.ServiceSession{Number: 1, Opened: row.Date <= today && row.SessionsOpened > 0, Closed: row.Date <= today && row.SessionsClosed > 0}
		return garage.EvaluatePreRideTask(task, row.ID, session, nil, input, evidence)
	case scheduleStorage:
		return garage.EvaluateServiceStorageTask(task, garage.ServiceStoragePeriod{ID: row.ID, From: row.Date, Return: row.FinishDate}, input, evidence)
	default:
		event := garage.ServiceEventOccurrence{ID: row.ID, Date: row.Date, TimeZone: row.TimeZone, CompletedOn: row.FinishDate, Cancelled: row.Cancelled || seriesCancelled}
		if task.Phase == garage.ServiceEventPreSession {
			event.Sessions = []garage.ServiceSession{{Number: task.Session, Opened: task.Session <= row.SessionsOpened, Closed: task.Session <= row.SessionsClosed}}
		}
		return garage.EvaluateServiceEventTask(task, event, now, input, evidence)
	}
}
