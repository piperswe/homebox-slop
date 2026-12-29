package garage

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

type ServiceEventSeries struct {
	FirstDate string                   `json:"firstDate"`
	Repeat    *ServiceCalendarInterval `json:"repeat,omitempty"`
}

// Date returns the original local date of a one-based occurrence. An event
// may move independently while retaining the generated occurrence's identity.
func (s ServiceEventSeries) Date(occurrence int) (string, error) {
	first, err := parseScheduleDay(s.FirstDate)
	if err != nil {
		return "", err
	}
	if occurrence < 1 || occurrence > maxServiceSlot || (occurrence > 1 && s.Repeat == nil) {
		return "", fmt.Errorf("%w: invalid event occurrence", ErrServiceInterval)
	}
	if s.Repeat == nil {
		return s.FirstDate, nil
	}
	if err := s.Repeat.validate(); err != nil {
		return "", err
	}
	span, err := repeatCalendarInterval(*s.Repeat, occurrence-1, ServiceCalendarInterval{})
	if err != nil {
		return "", err
	}
	return span.after(first)
}

type ServiceEventOccurrence struct {
	ID          uuid.UUID        `json:"id"`
	Date        string           `json:"date"`
	TimeZone    string           `json:"timeZone"`
	CompletedOn string           `json:"completedOn,omitempty"`
	Cancelled   bool             `json:"cancelled"`
	Sessions    []ServiceSession `json:"sessions"`
}

type ServiceSession struct {
	Number int  `json:"number"`
	Opened bool `json:"opened"`
	Closed bool `json:"closed"`
}

type ServiceTaskPhase string

const (
	ServiceEventPreparation ServiceTaskPhase = "preparation"
	ServiceEventPreSession  ServiceTaskPhase = "pre_session"
	ServiceEventPost        ServiceTaskPhase = "post_event"
	ServicePreRide          ServiceTaskPhase = "pre_ride"
	ServiceStoragePrep      ServiceTaskPhase = "storage_prep"
	ServiceStorageReturn    ServiceTaskPhase = "storage_return"
)

type ServiceContextTask struct {
	RuleID     uuid.UUID        `json:"ruleId"`
	RevisionID uuid.UUID        `json:"revisionId"`
	Target     ServiceTarget    `json:"target"`
	Phase      ServiceTaskPhase `json:"phase"`
	Days       int              `json:"days"`
	Session    int              `json:"session,omitempty"`
}

type ServiceTaskCompletion struct {
	Occurrence ServiceOccurrenceKey
	Service    ServiceCompletion
	// Window is copied from the accepted occurrence. Rescheduling changes
	// pending work; corrections to this evidence are checked against its
	// original window.
	Window ServiceDateRange
}

type ServiceTaskProgress struct {
	ServiceIntervalProgress
	Window          *ServiceDateRange `json:"calendarWindow,omitempty"`
	CompletionID    uuid.UUID         `json:"completionId,omitempty"`
	ChecklistLinkID uuid.UUID         `json:"checklistLinkId,omitempty"`
}

func newContextTaskProgress(task ServiceContextTask, contextID uuid.UUID, suppression string) (ServiceTaskProgress, error) {
	if task.RuleID == uuid.Nil || task.RevisionID == uuid.Nil || contextID == uuid.Nil || task.Target.Operation == "" || task.Target.Effect == "" || task.Days < 0 || task.Days > 36600 || task.Session < 0 {
		return ServiceTaskProgress{}, fmt.Errorf("%w: invalid scoped service task", ErrServiceInterval)
	}
	result := ServiceTaskProgress{ServiceIntervalProgress: ServiceIntervalProgress{
		RuleID: task.RuleID, Target: task.Target, State: ScheduleWaiting, Reasons: []string{}, Suppression: suppression,
		Occurrence: ServiceOccurrenceKey{RevisionID: task.RevisionID, Slot: 1, ContextID: contextID, Phase: string(task.Phase), Session: task.Session},
	}}
	return result, nil
}

func (r *ServiceTaskProgress) matchCompletion(completion *ServiceTaskCompletion, today string) (bool, error) {
	if completion == nil || completion.Occurrence != r.Occurrence || !completion.Service.Verified || completion.Service.ID == uuid.Nil || completion.Service.Target != r.Target {
		return false, nil
	}
	if err := completion.Window.validate(); err != nil {
		return false, err
	}
	if err := completion.Service.At.validate(); err != nil {
		return false, err
	}
	observed := completion.Service.At.Dates
	if observed.Earliest == "" || observed.Latest > today {
		return false, nil
	}
	if completion.Window.Earliest != "" && (observed.Earliest < completion.Window.Earliest || observed.Latest > completion.Window.Latest) {
		return false, nil
	}
	r.State = ScheduleCompleted
	r.CompletionID = completion.Service.ID
	if completion.Window.Earliest != "" {
		r.Window = &completion.Window
	}
	return true, nil
}

func EvaluateServiceEventTask(task ServiceContextTask, event ServiceEventOccurrence, now time.Time, input ServiceIntervalInputs, completion *ServiceTaskCompletion) (ServiceTaskProgress, error) {
	result, err := newContextTaskProgress(task, event.ID, input.Suppression)
	if err != nil {
		return ServiceTaskProgress{}, err
	}
	if event.TimeZone == "" || event.TimeZone == "Local" {
		return ServiceTaskProgress{}, fmt.Errorf("%w: the event needs a time zone, such as America/Chicago", ErrServiceInterval)
	}
	zone, err := time.LoadLocation(event.TimeZone)
	if err != nil {
		return ServiceTaskProgress{}, fmt.Errorf("%w: invalid event time zone", ErrServiceInterval)
	}
	today := now.In(zone).Format(time.DateOnly)
	date, err := parseScheduleDay(event.Date)
	if err != nil {
		return ServiceTaskProgress{}, err
	}
	if done, err := result.matchCompletion(completion, today); done || err != nil {
		return result, err
	}
	if event.Cancelled {
		result.State = ScheduleCancelled
		return result, nil
	}
	switch task.Phase {
	case ServiceEventPreparation:
		from := date.AddDate(0, 0, -task.Days).Format(time.DateOnly)
		result.setTaskWindow(today, from, event.Date)
	case ServiceEventPreSession:
		if task.Session < 1 {
			return ServiceTaskProgress{}, fmt.Errorf("%w: choose an event session", ErrServiceInterval)
		}
		for _, session := range event.Sessions {
			if session.Number == task.Session {
				result.setSessionState(session)
				break
			}
		}
	case ServiceEventPost:
		if event.CompletedOn != "" {
			completedOn, err := parseScheduleDay(event.CompletedOn)
			if err != nil || event.CompletedOn > today {
				return ServiceTaskProgress{}, fmt.Errorf("%w: enter the completed event's local date", ErrServiceInterval)
			}
			until := completedOn.AddDate(0, 0, task.Days)
			if until.Year() > 9999 {
				until = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)
			}
			result.setTaskWindow(today, event.CompletedOn, until.Format(time.DateOnly))
		}
	default:
		return ServiceTaskProgress{}, fmt.Errorf("%w: unsupported event task phase", ErrServiceInterval)
	}
	input.Today = today
	result.applyDecision(input)
	return result, nil
}

func (r *ServiceTaskProgress) setTaskWindow(today, from, until string) {
	r.Window = &ServiceDateRange{Earliest: from, Latest: until}
	switch {
	case today > until:
		r.State = ScheduleOverdue
	case today >= from:
		r.State = ScheduleDue
	default:
		r.State = ScheduleUpcoming
	}
}

func (r *ServiceTaskProgress) setSessionState(session ServiceSession) {
	switch {
	case session.Closed:
		r.State = ScheduleOverdue
		r.Reasons = append(r.Reasons, "session_closed_without_check")
	case session.Opened:
		r.State = ScheduleDue
		r.Reasons = append(r.Reasons, "session_check_requested")
	}
}

type ServiceStoragePeriod struct {
	ID     uuid.UUID `json:"id"`
	From   string    `json:"from"`
	Return string    `json:"return,omitempty"`
}

func (s ServiceStoragePeriod) Validate() error {
	if s.ID == uuid.Nil {
		return fmt.Errorf("%w: storage period must have an identity", ErrServiceInterval)
	}
	if _, err := parseScheduleDay(s.From); err != nil {
		return err
	}
	if s.Return != "" {
		if _, err := parseScheduleDay(s.Return); err != nil {
			return err
		}
		if s.Return < s.From {
			return fmt.Errorf("%w: return date precedes storage", ErrServiceInterval)
		}
	}
	return nil
}

func (s ServiceStoragePeriod) Contains(today string) bool {
	return s.From <= today && (s.Return == "" || today < s.Return)
}

func EvaluateServiceStorageTask(task ServiceContextTask, storage ServiceStoragePeriod, input ServiceIntervalInputs, completion *ServiceTaskCompletion) (ServiceTaskProgress, error) {
	if err := storage.Validate(); err != nil {
		return ServiceTaskProgress{}, err
	}
	if _, err := parseScheduleDay(input.Today); err != nil {
		return ServiceTaskProgress{}, err
	}
	result, err := newContextTaskProgress(task, storage.ID, input.Suppression)
	if err != nil {
		return ServiceTaskProgress{}, err
	}
	if done, err := result.matchCompletion(completion, input.Today); done || err != nil {
		return result, err
	}
	switch task.Phase {
	case ServiceStoragePrep:
		start, _ := parseScheduleDay(storage.From)
		result.setTaskWindow(input.Today, start.AddDate(0, 0, -task.Days).Format(time.DateOnly), storage.From)
	case ServiceStorageReturn:
		if storage.Return != "" {
			day, _ := parseScheduleDay(storage.Return)
			result.setTaskWindow(input.Today, storage.Return, day.AddDate(0, 0, task.Days).Format(time.DateOnly))
		}
	default:
		return ServiceTaskProgress{}, fmt.Errorf("%w: unsupported storage task phase", ErrServiceInterval)
	}
	result.applyDecision(input)
	return result, nil
}

func EvaluatePreRideTask(task ServiceContextTask, rideID uuid.UUID, ride ServiceSession, storage *ServiceStoragePeriod, input ServiceIntervalInputs, completion *ServiceTaskCompletion) (ServiceTaskProgress, error) {
	if task.Phase != ServicePreRide {
		return ServiceTaskProgress{}, fmt.Errorf("%w: choose a pre-ride service task", ErrServiceInterval)
	}
	if _, err := parseScheduleDay(input.Today); err != nil {
		return ServiceTaskProgress{}, err
	}
	if storage != nil {
		if err := storage.Validate(); err != nil {
			return ServiceTaskProgress{}, err
		}
	}
	result, err := newContextTaskProgress(task, rideID, input.Suppression)
	if err != nil {
		return ServiceTaskProgress{}, err
	}
	if done, err := result.matchCompletion(completion, input.Today); done || err != nil {
		return result, err
	}
	if storage != nil && storage.Contains(input.Today) && result.Suppression == "" {
		result.Suppression = "in_storage"
	}
	result.setSessionState(ride)
	result.applyDecision(input)
	return result, nil
}
