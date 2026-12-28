package garage

import (
	"errors"
	"fmt"
	"math"
	"time"
)

var ErrServiceInterval = errors.New("invalid service interval")

// ServiceDateRange is inclusive. Two equal dates indicate an exact day; an
// empty range has no confirmed date.
type ServiceDateRange struct {
	Earliest string `json:"earliest"`
	Latest   string `json:"latest"`
}

func (r ServiceDateRange) exact() bool {
	return r.Earliest != "" && r.Earliest == r.Latest
}

func (r ServiceDateRange) validate() error {
	if r == (ServiceDateRange{}) {
		return nil
	}
	if _, err := parseScheduleDay(r.Earliest); err != nil {
		return err
	}
	if _, err := parseScheduleDay(r.Latest); err != nil {
		return err
	}
	if r.Earliest > r.Latest {
		return fmt.Errorf("%w: earliest date follows latest date", ErrServiceInterval)
	}
	return nil
}

func parseScheduleDay(day string) (time.Time, error) {
	value, err := time.Parse(time.DateOnly, day)
	if err != nil || value.Year() < 100 || value.Format(time.DateOnly) != day {
		return time.Time{}, fmt.Errorf("%w: use a local calendar date", ErrServiceInterval)
	}
	return value, nil
}

// ServiceCalendarInterval adds calendar months first, clamping the anchor's
// day to the target month's last day, then adds elapsed calendar days.
type ServiceCalendarInterval struct {
	Months int `json:"months"`
	Days   int `json:"days"`
}

func (i ServiceCalendarInterval) validate() error {
	if i.Months < 0 || i.Months > 1200 || i.Days < 0 || i.Days > 36600 || i == (ServiceCalendarInterval{}) {
		return fmt.Errorf("%w: enter a positive calendar interval of up to 1200 months and 36600 days", ErrServiceInterval)
	}
	return nil
}

func repeatCalendarInterval(interval ServiceCalendarInterval, repeat int, initial ServiceCalendarInterval) (ServiceCalendarInterval, error) {
	if repeat < 0 || (repeat != 0 && (interval.Months > (math.MaxInt-initial.Months)/repeat ||
		interval.Days > (math.MaxInt-initial.Days)/repeat)) {
		return ServiceCalendarInterval{}, fmt.Errorf("%w: calendar interval exceeds the supported range", ErrServiceInterval)
	}
	return ServiceCalendarInterval{
		Months: initial.Months + repeat*interval.Months,
		Days:   initial.Days + repeat*interval.Days,
	}, nil
}

func (i ServiceCalendarInterval) after(anchor time.Time) (string, error) {
	if years := 9999 - anchor.Year() + 1; i.Months > years*12 || i.Days > years*366 {
		return "", fmt.Errorf("%w: calendar deadline is outside the supported date range", ErrServiceInterval)
	}
	// Starting this calculation at day 1 prevents AddDate from overflowing
	// short months. A fixed recurrence calls this with its original anchor.
	month := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, i.Months, 0)
	last := month.AddDate(0, 1, -1).Day()
	day := month.AddDate(0, 0, min(anchor.Day(), last)-1+i.Days)
	if day.Year() > 9999 {
		return "", fmt.Errorf("%w: calendar deadline is outside the supported date range", ErrServiceInterval)
	}
	return day.Format(time.DateOnly), nil
}

type ScheduleState string

const (
	ScheduleUpcoming  ScheduleState = "upcoming"
	ScheduleDueSoon   ScheduleState = "due_soon"
	ScheduleDue       ScheduleState = "due"
	ScheduleOverdue   ScheduleState = "overdue"
	ScheduleReview    ScheduleState = "review"
	ScheduleCompleted ScheduleState = "completed"
	ScheduleWaiting   ScheduleState = "waiting"
	ScheduleCancelled ScheduleState = "cancelled"
)

type ServiceDayRange struct {
	Minimum int64 `json:"minimum"`
	Maximum int64 `json:"maximum"`
}

type ServiceCalendarProgress struct {
	State     ScheduleState     `json:"state"`
	Reason    string            `json:"reason,omitempty"`
	Due       *ServiceDateRange `json:"due,omitempty"`
	Remaining *ServiceDayRange  `json:"remainingDays,omitempty"`
	Elapsed   *ServiceDayRange  `json:"elapsedDays,omitempty"`
}

func evaluateCalendar(today string, elapsedFrom, thresholdFrom ServiceDateRange, interval ServiceCalendarInterval, leadDays int) (ServiceCalendarProgress, error) {
	result := ServiceCalendarProgress{State: ScheduleReview, Reason: "missing_service_date"}
	for _, bounds := range []ServiceDateRange{elapsedFrom, thresholdFrom} {
		if err := bounds.validate(); err != nil {
			return ServiceCalendarProgress{}, err
		}
	}
	if elapsedFrom.Earliest != "" {
		result.Elapsed = &ServiceDayRange{
			Minimum: calendarDays(elapsedFrom.Latest, today), Maximum: calendarDays(elapsedFrom.Earliest, today),
		}
	}
	if thresholdFrom.Earliest == "" {
		return result, nil
	}
	start, _ := parseScheduleDay(thresholdFrom.Earliest)
	end, _ := parseScheduleDay(thresholdFrom.Latest)
	earliest, err := interval.after(start)
	if err != nil {
		return ServiceCalendarProgress{}, err
	}
	latest, err := interval.after(end)
	if err != nil {
		return ServiceCalendarProgress{}, err
	}
	result.Due = &ServiceDateRange{Earliest: earliest, Latest: latest}
	result.Remaining = &ServiceDayRange{Minimum: calendarDays(today, earliest), Maximum: calendarDays(today, latest)}
	result.State, result.Reason = dueDateState(today, *result.Due, int64(leadDays))
	return result, nil
}

func dueDateState(today string, due ServiceDateRange, leadDays int64) (ScheduleState, string) {
	switch {
	case today > due.Latest:
		return ScheduleOverdue, "calendar_threshold_exceeded"
	case today == due.Latest:
		return ScheduleDue, "calendar_threshold_reached"
	case today >= due.Earliest:
		return ScheduleReview, "within_due_date_range"
	case calendarDays(today, due.Earliest) <= leadDays:
		return ScheduleDueSoon, "calendar_lead_window"
	default:
		return ScheduleUpcoming, ""
	}
}
