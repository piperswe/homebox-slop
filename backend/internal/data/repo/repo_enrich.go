package repo

import "github.com/sysadminsmedia/homebox/backend/internal/data/ent"

// EnrichRepository stores what item enrichment keeps per collection. Every
// method takes the collection ID and reads or writes that collection only.
type EnrichRepository struct {
	db *ent.Client
}

// NewEnrichRepository returns the repository for the given client.
func NewEnrichRepository(db *ent.Client) *EnrichRepository {
	return &EnrichRepository{db: db}
}
