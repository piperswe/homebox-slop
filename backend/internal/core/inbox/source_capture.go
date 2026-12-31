package inbox

import "github.com/sysadminsmedia/homebox/backend/internal/data/repo"

// Capture links to a single pending draft in the vehicle's Imports panel.
func Capture(r repo.CaptureDraftRow) Entry {
	a := open("/garage/" + r.ItemID.String() + "?tab=more&section=imports&draft=" + r.ID.String())
	a.Label = "inbox.actions.review"
	return Entry{
		ID: "capture:" + r.ID.String(), Source: "capture",
		ItemID: &r.ItemID, ItemName: r.ItemName,
		Statement: r.Task, At: r.CreatedAt,
		Evidence: []Evidence{},
		Actions:  []Action{a, button("discard")},
	}
}
