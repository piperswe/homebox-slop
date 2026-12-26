package reminders

import "time"

// NextCalendarDay returns the first instant when the local calendar date
// changes. An offset change at midnight can skip or repeat part of that day.
func NextCalendarDay(now time.Time, zone *time.Location) time.Time {
	local := now.In(zone)
	for {
		year, month, day := local.Date()
		_, offset := local.Zone()
		midnight := time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(offset) * time.Second)
		_, transition := local.ZoneBounds()
		if transition.IsZero() || transition.After(midnight) {
			return midnight
		}
		local = transition.In(zone)
		if newYear, newMonth, newDay := local.Date(); newYear != year || newMonth != month || newDay != day {
			return transition.UTC()
		}
	}
}
