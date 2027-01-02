// Package repo provides the data access layer for the application.
package repo

import (
	"context"

	"entgo.io/ent/dialect"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// AllRepos is a container for all the repository interfaces
type AllRepos struct {
	Users               *UserRepository
	AuthTokens          *TokenRepository
	PasswordResetTokens *PasswordResetTokenRepository
	APIKeys             *APIKeyRepository
	FederatedCreds      *FederatedCredentialRepository
	Passkeys            *PasskeyRepository
	Groups              *GroupRepository
	Entities            *EntityRepository
	EntityTypes         *EntityTypeRepository
	EntityTemplates     *EntityTemplatesRepository
	Tags                *TagRepository
	Attachments         *AttachmentRepo
	MaintEntry          *MaintenanceEntryRepository
	Notifiers           *NotifierRepository
	Exports             *ExportRepository
	LabelTemplates      *LabelTemplatesRepository
	Value               *ValueRepository
	Garage              *GarageRepository
	Receipts            *ReceiptRepository
	Enrich              *EnrichRepository
	Inbox               *InboxRepository
	ItemHistory         *ItemHistoryRepository
}

// New constructs the repository container. searchEngine selects the free-text
// search implementation; nil falls back to the default database engine.
func New(db *ent.Client, bus *eventbus.EventBus, storage config.Storage, pubSubConn string, thumbnail config.Thumbnail, searchEngine search.Engine) *AllRepos {
	if searchEngine == nil {
		searchEngine = search.NewDatabaseEngine(db)
	}
	RegisterHistory(db)
	attachments := &AttachmentRepo{thumbnails: new(thumbnailCache), db: db, storage: storage, pubSubConn: pubSubConn, thumbnail: thumbnail, bus: bus}
	entities := &EntityRepository{db: db, bus: bus, attachments: attachments, search: searchEngine}
	// Some embedders and tests use an Ent-created schema without migrations.
	var indexes int
	query := "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'entities_group_natural_asc'"
	if db.Dialect() == dialect.Postgres {
		query = "SELECT COUNT(*) FROM pg_class WHERE oid = to_regclass('entities_group_natural_asc')"
	}
	entities.naturalIndex = db.Sql().QueryRowContext(context.Background(), query).Scan(&indexes) == nil && indexes > 0
	if embedding, ok := searchEngine.(*search.EmbeddingEngine); ok {
		embedding.SetPhotoIndexer(entities.IndexGroupPhotos)
	}
	enrich := NewEnrichRepository(db, bus)
	enrich.attachments = attachments
	return &AllRepos{
		Users:               &UserRepository{db},
		AuthTokens:          &TokenRepository{db},
		PasswordResetTokens: &PasswordResetTokenRepository{db},
		APIKeys:             NewAPIKeyRepository(db),
		FederatedCreds:      NewFederatedCredentialRepository(db),
		Passkeys:            NewPasskeyRepository(db),
		Groups:              NewGroupRepository(db),
		Entities:            entities,
		EntityTypes:         &EntityTypeRepository{db, bus},
		EntityTemplates:     &EntityTemplatesRepository{db, bus},
		Tags:                &TagRepository{db, bus},
		Attachments:         attachments,
		MaintEntry:          &MaintenanceEntryRepository{db},
		Notifiers:           NewNotifierRepository(db),
		Exports:             &ExportRepository{db},
		LabelTemplates:      &LabelTemplatesRepository{db, bus},
		Value:               &ValueRepository{db},
		Garage:              &GarageRepository{db},
		Receipts:            &ReceiptRepository{db, attachments},
		Enrich:              enrich,
		Inbox:               &InboxRepository{db: db},
		ItemHistory:         &ItemHistoryRepository{db},
	}
}
