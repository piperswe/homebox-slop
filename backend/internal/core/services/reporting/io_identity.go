package reporting

import (
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const generatedCSVRefPrefix = "homebox-export:"

// GeneratedCSVRefMatchesID identifies the stable fallback used in standard
// exports of rows without a persisted import reference. A suffix is used only
// if an explicit ref already occupies the UUID-derived value.
func GeneratedCSVRefMatchesID(ref string, id uuid.UUID) bool {
	if id == uuid.Nil {
		return false
	}
	base := generatedCSVRefPrefix + id.String()
	if ref == base {
		return true
	}
	suffix, ok := strings.CutPrefix(ref, base+":")
	n, err := strconv.Atoi(suffix)
	return ok && err == nil && n > 0 && strconv.Itoa(n) == suffix
}

// csvExportRefs reserves all original references first and supplies a stable,
// collision-free fallback for ordinary records. It never modifies the source
// inventory. Every link in the sheet uses this same identity map.
func csvExportRefs(entities []repo.EntityOut) map[uuid.UUID]string {
	refs := make(map[uuid.UUID]string, len(entities))
	used := make(map[string]bool, len(entities))
	for _, entity := range entities {
		if entity.ImportRef != "" {
			refs[entity.ID] = entity.ImportRef
			used[entity.ImportRef] = true
		}
	}
	for _, entity := range entities {
		if entity.ImportRef != "" || entity.ID == uuid.Nil {
			continue
		}
		base := generatedCSVRefPrefix + entity.ID.String()
		ref := base
		for suffix := 1; used[ref]; suffix++ {
			ref = base + ":" + strconv.Itoa(suffix)
		}
		used[ref] = true
		refs[entity.ID] = ref
	}
	return refs
}

// A generated location link is necessary when any ancestor has a same-named
// sibling. Unique paths keep the prior editable path-only behavior for
// previously unreferenced locations. Existing explicit refs remain exact.
func csvLocationLinkRefs(entities []repo.EntityOut, refs map[uuid.UUID]string) map[uuid.UUID]string {
	type siblingKey struct {
		parent uuid.UUID
		name   string
	}
	keys := make(map[uuid.UUID]siblingKey)
	counts := make(map[siblingKey]int)
	links := make(map[uuid.UUID]string)
	for _, row := range entities {
		if row.EntityType == nil || !row.EntityType.IsLocation {
			continue
		}
		parent := uuid.Nil
		if row.Parent != nil {
			parent = row.Parent.ID
		}
		key := siblingKey{parent: parent, name: row.Name}
		keys[row.ID] = key
		counts[key]++
		if row.ImportRef != "" {
			links[row.ID] = row.ImportRef
		}
	}
	memo := make(map[uuid.UUID]bool, len(keys))
	for id := range keys {
		if _, done := memo[id]; done {
			continue
		}
		seen := map[uuid.UUID]bool{}
		var path []uuid.UUID
		ambiguous := false
		for cur := id; cur != uuid.Nil; {
			if cached, ok := memo[cur]; ok {
				ambiguous = cached
				break
			}
			key, ok := keys[cur]
			if !ok || seen[cur] {
				break
			}
			seen[cur] = true
			path = append(path, cur)
			if counts[key] > 1 {
				ambiguous = true
				break
			}
			cur = key.parent
		}
		for _, member := range path {
			memo[member] = ambiguous
			if ambiguous {
				links[member] = refs[member]
			}
		}
	}
	return links
}
