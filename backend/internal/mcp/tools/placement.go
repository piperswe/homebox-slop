package tools

import (
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func indexEntities(entities []repo.EntityOut) map[uuid.UUID]repo.EntityOut {
	byID := make(map[uuid.UUID]repo.EntityOut, len(entities))
	for _, e := range entities {
		byID[e.ID] = e
	}
	return byID
}

func isLocationEntity(e repo.EntityOut) bool {
	return e.EntityType != nil && e.EntityType.IsLocation
}

// overrideLocation returns the location e names explicitly, if it is one.
func overrideLocation(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) (repo.EntityOut, bool) {
	if e.EntitySummary.Location == nil {
		return repo.EntityOut{}, false
	}
	loc, ok := byID[e.EntitySummary.Location.ID]
	return loc, ok && isLocationEntity(loc)
}

// maxPlacementDepth is how far up the repository looks for a location, see
// effectiveLocationCTE. An item nested deeper has none there either.
const maxPlacementDepth = 64

// effectiveLocation is e's own location override, else its nearest location
// ancestor, matching EntityOut.Location as returned for a single entity.
func effectiveLocation(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) *repo.EntityOut {
	if loc, ok := overrideLocation(byID, e); ok {
		return &loc
	}
	// The bound also ends a loop.
	for depth := 0; depth < maxPlacementDepth && e.Parent != nil; depth++ {
		parent, ok := byID[e.Parent.ID]
		if !ok {
			break
		}
		if isLocationEntity(parent) {
			return &parent
		}
		e = parent
	}
	return nil
}

// isUnder reports whether e sits in the subtree of root, which may be a location
// or an item. Below a location it follows the location tree: e's effective
// location, and then the locations around that. Below an item it follows
// containment, unless an entity on the way has a location of its own.
func isUnder(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut, root uuid.UUID) bool {
	seen := map[uuid.UUID]bool{}
	if at, ok := byID[root]; ok && isLocationEntity(at) {
		for loc := effectiveLocation(byID, e); loc != nil && !seen[loc.ID]; loc = effectiveLocation(byID, *loc) {
			if loc.ID == root {
				return true
			}
			seen[loc.ID] = true
		}
		return false
	}
	for !seen[e.ID] {
		seen[e.ID] = true
		next, ok := overrideLocation(byID, e)
		if !ok {
			if e.Parent == nil {
				return false
			}
			if next, ok = byID[e.Parent.ID]; !ok {
				return false
			}
		}
		if next.ID == root {
			return true
		}
		e = next
	}
	return false
}
