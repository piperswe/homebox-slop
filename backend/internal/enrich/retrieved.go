package enrich

import (
	"crypto/rand"
	"encoding/hex"
	"maps"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

// Retrieved is an attempt-local evidence ledger. Its zero value is ready for use.
type Retrieved struct {
	pages                      map[string]string
	turn                       int
	listings                   map[string]listingRecord
	searches                   []searchRecord
	receiptLines               map[uuid.UUID]uuid.UUID
	mu                         sync.RWMutex
	attempted, fetched         map[string]bool
	denied, linkable, mentions map[string]bool
	links                      map[[2]string]bool
	ids, images                map[uuid.UUID]bool
	lookups                    map[lookupField]bool
}

var _ sources.Retrieval = (*Retrieved)(nil)

func urlKey(u string) string {
	key, _, _ := strings.Cut(u, "#")
	return key
}

// Attempted records a request without granting permission to link.
func (r *Retrieved) Attempted(u string) { r.recordURL(u, false) }

// Fetched records a URL whose content the attempt received.
func (r *Retrieved) Fetched(u string) { r.recordURL(u, true) }

// AddURL is for successful retrievals only.
func (r *Retrieved) AddURL(u string) { r.Fetched(u) }

func (r *Retrieved) recordURL(u string, fetched bool) {
	key := urlKey(u)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attempted == nil {
		r.attempted = make(map[string]bool)
		r.fetched = make(map[string]bool)
	}
	r.attempted[key] = true
	if fetched {
		r.fetched[key] = true
	}
}

// HasAttempted includes refused and failed requests.
func (r *Retrieved) HasAttempted(u string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.attempted[urlKey(u)]
}

// HasURL requires fetched evidence.
func (r *Retrieved) HasURL(u string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.fetched[urlKey(u)]
}

// AddID records an attachment or receipt handed to this attempt.
func (r *Retrieved) AddID(id uuid.UUID) { r.recordID(id, false) }

// AddImage records an attachment actually supplied as an image.
func (r *Retrieved) AddImage(id uuid.UUID) { r.recordID(id, true) }

func (r *Retrieved) recordID(id uuid.UUID, image bool) {
	if id == uuid.Nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids == nil {
		r.ids = make(map[uuid.UUID]bool)
		r.images = make(map[uuid.UUID]bool)
	}
	r.ids[id] = true
	if image {
		r.images[id] = true
	}
}

// HasID checks whether this attempt received the attachment or receipt.
func (r *Retrieved) HasID(id uuid.UUID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ids[id]
}

// HasImage distinguishes image evidence from attachment metadata.
func (r *Retrieved) HasImage(id uuid.UUID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.images[id]
}

type lookupField struct{ source, field string }

// AddLookup records the fields actually returned by a keyed source.
func (r *Retrieved) AddLookup(source string, fields ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lookups == nil {
		r.lookups = make(map[lookupField]bool)
	}
	for _, field := range fields {
		if source != "" && field != "" {
			r.lookups[lookupField{source, field}] = true
		}
	}
}

// HasLookup reports whether that source supplied that field in this attempt.
func (r *Retrieved) HasLookup(source, field string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lookups[lookupField{source, field}]
}

func (r *Retrieved) mark(set *map[string]bool, u string) {
	key := urlKey(u)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if *set == nil {
		*set = map[string]bool{}
	}
	(*set)[key] = true
}

// Deny permanently overrides any evidence that would permit a link.
func (r *Retrieved) Deny(u string) { r.mark(&r.denied, u) }

// CarryDenied copies destination denials without carrying fetched evidence.
func (r *Retrieved) CarryDenied(prev *Retrieved) {
	if prev == nil {
		return
	}
	prev.mu.RLock()
	denied := maps.Clone(prev.denied)
	prev.mu.RUnlock()
	for u := range denied {
		r.Deny(u)
	}
}

// Linkable admits a successful retrieval or a link-eligible refusal.
func (r *Retrieved) Linkable(u string) { r.mark(&r.linkable, u) }

// CanLink excludes any address denied in this or an earlier attempt.
func (r *Retrieved) CanLink(u string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := urlKey(u)
	return r.linkable[key] && !r.denied[key]
}

// Mention records exact model evidence independent of the URL.
func (r *Retrieved) Mention(u string) { r.mark(&r.mentions, u) }

// Mentions reports whether the resource names the model.
func (r *Retrieved) Mentions(u string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.mentions[urlKey(u)]
}

// Linked accumulates contextual matches across repeated anchors.
func (r *Retrieved) Linked(page, target string, near bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.links == nil {
		r.links = map[[2]string]bool{}
	}
	key := [2]string{urlKey(page), urlKey(target)}
	r.links[key] = r.links[key] || near
}

// HasLink requires an anchor with nearby model evidence. The caller must
// also verify the referring page's trust and retrieval.
func (r *Retrieved) HasLink(page, target string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.links[[2]string{urlKey(page), urlKey(target)}]
}

func (r *Retrieved) deniedURL(raw string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.denied[urlKey(raw)]
}

type listingRecord struct {
	listing sources.Listing
	turn    int
}
type searchRecord struct {
	tool    string
	success bool
	turn    int
}

// NextTurn makes only the preceding replies available as supporting evidence.
func (r *Retrieved) NextTurn() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turn++
}

// AddListing creates an opaque reference scoped to this attempt.
func (r *Retrieved) AddListing(l sources.Listing) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.listings == nil {
		r.listings = map[string]listingRecord{}
	}
	for {
		var id [4]byte
		rand.Read(id[:])
		h := "L" + hex.EncodeToString(id[:])
		if _, exists := r.listings[h]; !exists {
			r.listings[h] = listingRecord{l, r.turn}
			return h
		}
	}
}

// Listing returns a copy of a record the model could already have seen.
func (r *Retrieved) Listing(handle string) (sources.Listing, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	row, ok := r.listings[handle]
	if !ok || row.turn >= r.turn {
		return sources.Listing{}, false
	}
	return row.listing, true
}

// RecordSearch records the outcome of a single tool call, including empty results.
func (r *Retrieved) RecordSearch(tool string, success bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.searches = append(r.searches, searchRecord{tool, success, r.turn})
}

// SuccessfulSearch reports whether an earlier turn returned a successful search.
func (r *Retrieved) SuccessfulSearch() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.searches {
		if s.success && s.turn < r.turn {
			return true
		}
	}
	return false
}
