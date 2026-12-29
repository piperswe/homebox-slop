package services

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type csvLocationKey struct {
	parentID uuid.UUID
	name     string
}

// Index each sibling separately. Names and paths are display values, not
// identity keys; explicit import references are resolved against the group.
type csvLocationIndex struct {
	byKey map[csvLocationKey]map[uuid.UUID]struct{}
	byID  map[uuid.UUID]csvLocationKey
}

func newCSVLocationIndex() *csvLocationIndex {
	return &csvLocationIndex{
		byKey: make(map[csvLocationKey]map[uuid.UUID]struct{}),
		byID:  make(map[uuid.UUID]csvLocationKey),
	}
}

func (idx *csvLocationIndex) put(id, parentID uuid.UUID, name string) {
	if old, ok := idx.byID[id]; ok {
		delete(idx.byKey[old], id)
	}
	key := csvLocationKey{parentID: parentID, name: name}
	if idx.byKey[key] == nil {
		idx.byKey[key] = make(map[uuid.UUID]struct{})
	}
	idx.byKey[key][id] = struct{}{}
	idx.byID[id] = key
}

func (idx *csvLocationIndex) children(parentID uuid.UUID, name string) []uuid.UUID {
	matches := idx.byKey[csvLocationKey{parentID: parentID, name: name}]
	ids := make([]uuid.UUID, 0, len(matches))
	for id := range matches {
		ids = append(ids, id)
	}
	return ids
}

func csvHasLocation(sheet *reporting.IOSheet) bool {
	return sheet.Has("HB.location|HB.location_import_ref|" + reporting.CSVLocationPathJSON)
}

// Match a location row only after its parent has been resolved. A referenced
// row may adopt one unreferenced seed; differently referenced siblings are
// distinct entities. Never choose among multiple unreferenced candidates.
func matchCSVLocationRow(ctx context.Context, gid uuid.UUID, row reporting.ExportCSVRow, parentID uuid.UUID, index *csvLocationIndex, work *repo.InventoryCSVTransaction) (uuid.UUID, error) {
	matches := index.children(parentID, row.Name)
	if row.ImportRef == "" {
		switch len(matches) {
		case 0:
			return uuid.Nil, nil
		case 1:
			return matches[0], nil
		default:
			return uuid.Nil, fmt.Errorf("ambiguous location row %q; supply HB.import_ref", row.Name)
		}
	}
	var candidate uuid.UUID
	for _, id := range matches {
		location, err := work.GetOneByGroup(ctx, gid, id)
		if err != nil {
			return uuid.Nil, err
		}
		if location.ImportRef != "" {
			continue
		}
		if candidate != uuid.Nil {
			return uuid.Nil, fmt.Errorf("ambiguous unreferenced location row %q", row.Name)
		}
		candidate = id
	}
	return candidate, nil
}

// References establish parent order independent of the human-readable path.
// Legacy rows still sort locations by path depth, then retain their order.
func csvImportOrder(rows []reporting.ExportCSVRow) ([]int, error) {
	order := make([]int, len(rows))
	byRef := make(map[string]int, len(rows))
	for i, row := range rows {
		order[i] = i
		if row.EntityKind == csvLocationKind && row.ImportRef != "" {
			if _, exists := byRef[row.ImportRef]; exists {
				return nil, fmt.Errorf("duplicate CSV location reference %q", row.ImportRef)
			}
			byRef[row.ImportRef] = i
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := rows[order[i]], rows[order[j]]
		al, bl := a.EntityKind == csvLocationKind, b.EntityKind == csvLocationKind
		if al != bl {
			return al
		}
		return al && len(a.Location) < len(b.Location)
	})
	result := make([]int, 0, len(rows))
	state := make([]uint8, len(rows))
	var visit func(int) error
	visit = func(i int) error {
		switch state[i] {
		case 1:
			return fmt.Errorf("cyclic CSV location references at row %d", i+2)
		case 2:
			return nil
		}
		state[i] = 1
		if rows[i].EntityKind == csvLocationKind {
			if parent, ok := byRef[rows[i].LocationImportRef]; ok {
				if err := visit(parent); err != nil {
					return err
				}
			}
		}
		state[i] = 2
		result = append(result, i)
		return nil
	}
	for _, i := range order {
		if err := visit(i); err != nil {
			return nil, err
		}
	}
	return result, nil
}
