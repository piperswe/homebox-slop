package enrich

import (
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

// Retrieved is an attempt-local evidence ledger. Its zero value is ready for use.
type Retrieved struct {
	mu                 sync.RWMutex
	attempted, fetched map[string]bool
	ids, images        map[uuid.UUID]bool
	lookups            map[lookupField]bool
}

var _ sources.Retrieval = (*Retrieved)(nil)

func urlKey(u string) string {
	key, _, _ := strings.Cut(u, "#")
	return key
}

// Attempted records a possible labeled link even when retrieval failed.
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
