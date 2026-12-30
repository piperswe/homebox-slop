package inbox

import "github.com/sysadminsmedia/homebox/backend/internal/data/repo"

// Maintenance projects due work using the collection's local date.
func Maintenance(r repo.MaintenanceEntryWithDetails) (Entry, bool) {
	if r.EffectiveStatus != repo.MaintenanceFilterStatusScheduled || !r.CompletedDate.Time().IsZero() || r.ScheduledDate.Time().IsZero() || r.ScheduledDate.String() > r.Today {
		return Entry{}, false
	}
	e := Entry{
		ID: "maintenance:" + r.ID.String(), Source: "maintenance",
		ItemID: &r.ItemID, ItemName: r.ItemName,
		Statement: r.Name, Detail: r.ScheduledDate.String(), At: r.ScheduledDate.Time(),
		Evidence: []Evidence{},
	}
	if r.AppointmentID == nil && r.ServiceVisitID == nil {
		e.Actions = append(e.Actions, button("complete"), button("snooze"))
	}
	e.Actions = append(e.Actions, open("/maintenance"))
	return e, true
}
