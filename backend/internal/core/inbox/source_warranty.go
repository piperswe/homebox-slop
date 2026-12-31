package inbox

import (
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// Warranties combines ordinary warranties and Garage terms without repeating linked items.
func Warranties(rows []repo.WarrantyRow, terms repo.GarageWarrantyOverview, from, to types.Date) []Entry {
	linked := map[uuid.UUID]bool{}
	var out []Entry
	for _, term := range terms.Warranties {
		expiry := types.DateFromString(term.ExpiresOn)
		if term.State == garage.CoverageExpired || expiry.Time().Before(from.Time()) || expiry.Time().After(to.Time()) {
			continue
		}
		if term.LegacyLinked {
			linked[term.ItemID] = true
		}
		out = append(out, warranty(term.ID, term.ItemID, term.ItemName, term.Name, expiry))
	}
	for _, r := range rows {
		if !linked[r.ID] {
			out = append(out, warranty(r.ID, r.ID, r.Name, "", r.Expires))
		}
	}
	return out
}

func warranty(id, item uuid.UUID, name, detail string, expires types.Date) Entry {
	return Entry{
		ID: "warranty:" + id.String() + ":" + expires.String(), Source: "warranty",
		ItemID: &item, ItemName: name,
		Statement: expires.String(), Detail: detail, At: expires.Time(),
		Evidence: []Evidence{},
		Actions:  []Action{open("/item/" + item.String()), button("dismiss")},
	}
}
