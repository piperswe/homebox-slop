package reminders

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestNextCalendarDayAtOffsetTransitions(t *testing.T) {
	for _, test := range []struct{ zone, from, want string }{
		{"America/Los_Angeles", "2026-03-08T08:30:00Z", "2026-03-09T07:00:00Z"},
		{"America/Los_Angeles", "2026-11-01T07:30:00Z", "2026-11-02T08:00:00Z"},
		{"Pacific/Apia", "2011-12-30T09:59:00Z", "2011-12-30T10:00:00Z"},
	} {
		t.Run(test.from, func(t *testing.T) {
			zone, err := time.LoadLocation(test.zone)
			require.NoError(t, err)
			now, err := time.Parse(time.RFC3339, test.from)
			require.NoError(t, err)
			require.Equal(t, test.want, NextCalendarDay(now, zone).Format(time.RFC3339))
		})
	}
}

const replaceEffect = "replace"

func dueStatus(target garage.ServiceTarget) garage.ServicePlanProgress {
	return garage.ServicePlanProgress{
		RuleName: "Change oil",
		ServiceIntervalProgress: garage.ServiceIntervalProgress{
			Target: target, State: garage.ScheduleDue,
			Occurrence: garage.ServiceOccurrenceKey{RevisionID: uuid.New(), Slot: 1},
		},
	}
}

func TestNoticesCoalesceAcrossPlansWithBooking(t *testing.T) {
	t.Parallel()
	today := "2027-02-03"
	oil := garage.ServiceTarget{Operation: "oil", Effect: replaceEffect}
	brakes := garage.ServiceTarget{Operation: "brakes", Effect: "inspect"}
	fl := garage.ServiceTarget{RoleID: uuid.New(), Operation: "oil", Effect: replaceEffect}
	statuses := []garage.ServicePlanProgress{dueStatus(oil), dueStatus(oil), dueStatus(brakes), dueStatus(fl)}
	booking := Booking{ID: uuid.New(), Name: "Workshop visit", Day: today, Targets: []Work{{Target: oil}, {Target: brakes}}}

	notices := Notices(today, statuses, []Booking{booking})
	require.Len(t, notices, 2)
	require.Equal(t, booking.ID, notices[0].BookingID)
	require.Len(t, notices[0].Sources, 4)
	require.Equal(t, fl, notices[1].Work.Target)
	require.Equal(t, statuses[1].Occurrence, notices[0].Sources[2].Occurrence)

	// A reschedule uses the same delivery identity and no longer coalesces
	// with work due today when the appointment moves into the future.
	booking.Day = "2027-02-04"
	notices = Notices(today, statuses, []Booking{booking})
	require.Len(t, notices, 3)
	require.Len(t, notices[0].Sources, 2)
	moved := Notices(booking.Day, statuses, []Booking{booking})
	require.Equal(t, Key{BookingID: booking.ID, Stage: Due}, moved[0].Sources[0].Key)
}

func TestNoticesKeepDistinctEventWindows(t *testing.T) {
	t.Parallel()
	today := "2027-02-03"
	target := garage.ServiceTarget{Operation: "brakes", Effect: "inspect"}
	w1, w2 := dueStatus(target), dueStatus(target)
	event := uuid.New()
	w1.Occurrence.ContextID, w2.Occurrence.ContextID = event, event
	w1.Occurrence.Phase, w2.Occurrence.Phase = string(garage.ServiceEventPreparation), string(garage.ServiceEventPreparation)
	w1.Window = &garage.ServiceDateRange{Earliest: "2027-02-01", Latest: today}
	w2.Window = &garage.ServiceDateRange{Earliest: "2027-02-02", Latest: today}
	booking := Booking{ID: uuid.New(), Day: today, Targets: []Work{ScheduleWork(w1)}}
	notices := Notices(today, []garage.ServicePlanProgress{w1, w2}, []Booking{booking})
	require.Len(t, notices, 2)
	require.Len(t, notices[0].Sources, 2)
	require.Equal(t, w1.Occurrence, notices[0].Sources[1].Occurrence)
	require.Equal(t, w2.Occurrence, notices[1].Sources[0].Occurrence)

	// Session tasks have no date window but still identify separate work.
	w1.Window, w2.Window = nil, nil
	w1.Occurrence.Phase, w2.Occurrence.Phase = string(garage.ServiceEventPreSession), string(garage.ServiceEventPreSession)
	w1.Occurrence.Session, w2.Occurrence.Session = 1, 2
	require.Len(t, Notices(today, []garage.ServicePlanProgress{w1, w2}, nil), 2)
}

func TestNoticesUseObservedUsageAndRespectOccurrenceDecisions(t *testing.T) {
	t.Parallel()
	today := "2027-02-03"
	target := garage.ServiceTarget{Operation: "oil", Effect: replaceEffect}
	est, actual, snoozed, skipped, disabled := dueStatus(target), dueStatus(target), dueStatus(target), dueStatus(target), dueStatus(target)
	est.State = garage.ScheduleUpcoming
	est.Usage = &garage.ServiceUsageProgress{ProjectedDueDate: today}
	actual.Usage = &garage.ServiceUsageProgress{State: garage.ScheduleDue, Measured: "100", Threshold: "100"}
	snoozed.Decision = &garage.ServiceOccurrenceDecision{Kind: garage.ServiceSnooze}
	skipped.Decision = &garage.ServiceOccurrenceDecision{Kind: garage.ServiceSkip}
	disabled.Suppression = "sold"
	notices := Notices(today, []garage.ServicePlanProgress{est, actual, snoozed, skipped, disabled}, nil)
	require.Len(t, notices, 1)
	require.Len(t, notices[0].Sources, 2)
	require.Equal(t, CheckReading, notices[0].Sources[0].Stage)
	require.Equal(t, Due, notices[0].Sources[1].Stage)
}

func TestCalendarCatchUpUsesDateOnlyAcrossDST(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	for _, tt := range []struct {
		name, deadline                  string
		before, afterJump, nextLocalDay string
	}{
		{"spring forward", "2027-03-14", "2027-03-14T05:59:59Z", "2027-03-14T08:00:00Z", "2027-03-15T05:00:00Z"},
		{"fall back", "2027-11-07", "2027-11-07T04:59:59Z", "2027-11-07T07:00:00Z", "2027-11-08T06:00:00Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			deadline, err := time.Parse(time.DateOnly, tt.deadline)
			require.NoError(t, err)
			anchor := deadline.AddDate(0, 0, -1).Format(time.DateOnly)
			rule := garage.ServiceIntervalRule{
				ID: uuid.New(), RevisionID: uuid.New(), Target: garage.ServiceTarget{Operation: "oil", Effect: replaceEffect},
				Mode: garage.ServiceRolling, Subsequent: garage.ServiceIntervalLimit{Calendar: &garage.ServiceCalendarInterval{Days: 1}},
				Start: &garage.ServiceStartingBaseline{ID: uuid.New(), At: garage.ServicePoint{Dates: garage.ServiceDateRange{Earliest: anchor, Latest: anchor}}},
			}
			lookup := func(at string) []Notice {
				instant, err := time.Parse(time.RFC3339, at)
				require.NoError(t, err)
				today := instant.In(zone).Format(time.DateOnly)
				current, err := garage.EvaluateServiceInterval(rule, garage.ServiceIntervalInputs{Today: today})
				require.NoError(t, err)
				return Notices(today, []garage.ServicePlanProgress{{ServiceIntervalProgress: current}}, nil)
			}
			require.Empty(t, lookup(tt.before))
			first, caughtUp := lookup(tt.afterJump), lookup(tt.nextLocalDay)
			require.Len(t, first, 1)
			require.Len(t, caughtUp, 1)
			require.Equal(t, first[0].Sources[0].Key, caughtUp[0].Sources[0].Key)
			require.Equal(t, tt.deadline, caughtUp[0].Sources[0].Day)
		})
	}
}
