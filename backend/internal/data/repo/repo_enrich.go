package repo

import (
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

// EnrichRepository stores collection-scoped enrichment data. Global workers
// discover work by claim, and settlement uses the individual reservation ID.
type EnrichRepository struct {
	db          *ent.Client
	bus         *eventbus.EventBus
	attachments *AttachmentRepo
}

// NewEnrichRepository accepts an optional mutation bus for item writes.
func NewEnrichRepository(db *ent.Client, buses ...*eventbus.EventBus) *EnrichRepository {
	r := &EnrichRepository{db: db}
	if len(buses) > 0 {
		r.bus = buses[0]
	}
	return r
}
