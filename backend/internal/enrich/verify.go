package enrich

import (
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// MatchesHistory compares a committed change with the writer's current-value
// encoding, including custom field UUIDs and the known flag on prices.
func MatchesHistory(item repo.EntityOut, row repo.ItemChange) bool {
	if row.Kind == repo.HistoryAttachmentAdded {
		for _, a := range item.Attachments {
			if row.RefID != nil && a.ID == *row.RefID {
				return true
			}
		}
		return false
	}
	c := Change{Field: repo.ChangeField(row.Kind, row.Field)}
	if row.RefID != nil {
		c.Ref = *row.RefID
	}
	if c.Field == "" {
		return false
	}
	if row.Kind == repo.HistoryCustomField {
		if _, ok := customRow(item, c); !ok {
			return false
		}
	}
	return currentText(item, c) == historyText(row, row.New)
}
