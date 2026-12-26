package reminders

import (
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

type Stage string

const (
	Approaching  Stage = "approaching"
	Due          Stage = "due"
	CheckReading Stage = "check_reading"
)

// StageCovered is used when resuming a restored collection. Reviewing work
// already due also covers its earlier prompt stages.
func StageCovered(stage, through Stage) bool {
	switch through {
	case Due:
		return true
	case Approaching:
		return stage == Approaching || stage == CheckReading
	case CheckReading:
		return stage == CheckReading
	default:
		return false
	}
}

// Key identifies a delivery to one destination. A correction to an existing
// occurrence keeps its source ID and stage.
type Key struct {
	Occurrence      garage.ServiceOccurrenceKey
	BookingID       uuid.UUID
	RenewalID       uuid.UUID
	CoverageID      uuid.UUID
	IssueFollowupID uuid.UUID
	Stage           Stage
}

// Work identifies a service obligation on a single item. Separate event
// sessions and completion windows remain distinct even when they need the same
// service operation. The caller scopes it to the item's collection and ID.
type Work struct {
	Target    garage.ServiceTarget
	ContextID uuid.UUID
	Phase     string
	Session   int
	Window    garage.ServiceDateRange
}

func ScheduleWork(progress garage.ServicePlanProgress) Work {
	work := Work{Target: progress.Target}
	switch garage.ServiceTaskPhase(progress.Occurrence.Phase) {
	case garage.ServiceEventPreparation, garage.ServiceEventPreSession, garage.ServiceEventPost,
		garage.ServicePreRide, garage.ServiceStoragePrep, garage.ServiceStorageReturn:
		work.ContextID = progress.Occurrence.ContextID
		work.Phase = progress.Occurrence.Phase
		work.Session = progress.Occurrence.Session
	}
	if progress.Window != nil {
		work.Window = *progress.Window
	}
	return work
}

type Source struct {
	Key
	Work Work
	Name string
	Day  string
}

type Booking struct {
	ID           uuid.UUID
	Name         string
	Day          string
	Targets      []Work
	DeadlineOnly bool // Pending work exists, but the schedule projection was limited.
}

// Selector lets a worker look up the current version of a notice after
// acquiring its write lock. It never authorizes delivery by itself.
type Selector struct {
	BookingID       uuid.UUID
	RenewalID       uuid.UUID
	CoverageID      uuid.UUID
	IssueFollowupID uuid.UUID
	Work            Work
}

type Notice struct {
	Selector
	Sources []Source
}

// Notices uses the current state, including deadlines crossed during downtime.
// Callers supply outstanding, eligible bookings and statuses for one item.
// Booking days use the collection calendar. Schedule statuses already reflect
// the relevant collection or event calendar.
func Notices(today string, statuses []garage.ServicePlanProgress, bookings []Booking) []Notice {
	var notices []Notice
	booked := make(map[Work]int)
	for _, booking := range bookings {
		if booking.Day == "" || booking.Day > today || (len(booking.Targets) == 0 && !booking.DeadlineOnly) {
			continue
		}
		for _, target := range booking.Targets {
			// Two independent appointments may include the same work. Keep
			// both appointment occurrences and assign schedule sources once.
			if _, exists := booked[target]; !exists {
				booked[target] = len(notices)
			}
		}
		notices = append(notices, Notice{
			Selector: Selector{BookingID: booking.ID},
			Sources:  []Source{{Key: Key{BookingID: booking.ID, Stage: Due}, Name: booking.Name, Day: booking.Day}},
		})
	}
	byWork := make(map[Work]int)
	for _, status := range statuses {
		source, ok := scheduleSource(today, status)
		if !ok {
			continue
		}
		index, found := booked[source.Work]
		if !found {
			index, found = byWork[source.Work]
			if !found {
				index = len(notices)
				byWork[source.Work] = index
				notices = append(notices, Notice{Selector: Selector{Work: source.Work}})
			}
		}
		notice := &notices[index]
		if !slices.ContainsFunc(notice.Sources, func(existing Source) bool { return existing.Key == source.Key }) {
			notice.Sources = append(notice.Sources, source)
		}
	}
	return notices
}

func scheduleSource(today string, status garage.ServicePlanProgress) (Source, bool) {
	if status.ApplicabilityReview || status.Suppression != "" || status.Decision != nil || status.Occurrence.RevisionID == uuid.Nil ||
		status.State == garage.ScheduleCompleted || status.State == garage.ScheduleCancelled || status.State == garage.ScheduleWaiting {
		return Source{}, false
	}
	source := Source{Key: Key{Occurrence: status.Occurrence}, Work: ScheduleWork(status), Name: status.RuleName}
	if status.Calendar != nil && status.Calendar.Due != nil && status.Calendar.State == status.State {
		source.Day = status.Calendar.Due.Latest
	}
	if status.Window != nil {
		source.Day = status.Window.Latest
	}
	switch {
	case status.State == garage.ScheduleDue || status.State == garage.ScheduleOverdue:
		source.Stage = Due
	case status.State == garage.ScheduleDueSoon:
		source.Stage = Approaching
	case status.Usage != nil && status.Usage.ProjectedDueDate != "" && status.Usage.ProjectedDueDate <= today:
		source.Stage = CheckReading
		source.Day = ""
	default:
		return Source{}, false
	}
	return source, true
}
