package inbox

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// Garage opens the item tab that owns a reminder occurrence.
func Garage(r repo.GarageDeadlineRow) Entry {
	return Entry{
		ID: "garage:" + r.ID.String(), Source: "garage",
		ItemID: &r.ItemID, ItemName: r.ItemName,
		Statement: r.Title, Detail: r.Stage, At: types.DateFromString(r.DueOn).Time(),
		Evidence: []Evidence{},
		Actions:  []Action{open("/garage/" + r.ItemID.String() + "?tab=" + r.Tab), button("snooze")},
	}
}
