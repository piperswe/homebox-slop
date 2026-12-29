package services

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"
	"gocloud.dev/pubsub"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/searchfold"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
)

// ExportSchemaVersion is the on-disk version of the export zip layout.
// Bump this when older importers would omit records or misinterpret the layout.
const ExportSchemaVersion = itemHistoryArchiveVersion
const maintenanceCostArchiveVersion = 24
const wheelWarningsArchiveVersion = 23
const attachmentOrganizationArchiveVersion = 22
const labelContactArchiveVersion = 21

const garageExportGroupScope = "group_id = ?"
const archivePartColumn = "part_id"
const archiveMeterColumn = "meter_id"

// entitiesTable is the on-disk name of the entities table. Hoisted out of
// the exportTables literal so the same string isn't repeated across every
// FK/scope reference that points back at it.
const (
	entitiesTable    = "entities"
	attachmentsTable = "attachments"
)

// Pubsub topic names used by the export and import workers.
const (
	TopicCollectionExport = "collection_export"
	TopicCollectionImport = "collection_import"
)

// Import limits are absolute process-safety boundaries, independent of the
// configurable compressed request-body allowance. Table rows are streamed,
// so these limits bound both archive expansion and the state retained while
// replaying attacker-controlled JSON.
const (
	maxImportZipEntries            = 100_000
	maxImportCentralDirectoryBytes = 16 << 20
	maxImportUncompressedBytes     = uint64(2 << 30)
	maxImportEntryBytes            = uint64(1 << 30)
	maxImportManifestBytes         = uint64(1 << 20)
	maxImportTableBytes            = uint64(128 << 20)
	maxImportJSONRowBytes          = 4 << 20
	maxImportRowsPerTable          = 100_000
	maxImportRowsTotal             = 250_000
	maxZipExpansionRatio           = uint64(100)
)

// ManifestFile is the name of the manifest entry inside the zip artifact.
const manifestFile = "manifest.json"

// attachmentsDir is the prefix inside the zip for attachment blobs.
const attachmentsDir = "attachments/"

// tableSpec describes how to extract one table's rows scoped to a group, and
// how to handle foreign keys on import.
//
// New fields/columns flow through automatically: export uses SELECT * and
// import builds INSERT from the JSON keys. Adding a new TABLE still requires
// editing this list and (probably) the dependency graph; same for adding a
// new FK column to an existing table that points at another exported table.
//
// Every foreign-key column on an exported table MUST be listed in exactly one
// of groupCols, userCols, fkCols, deferCols or omitColumns. The import introspects the
// destination schema's FK columns and refuses any row carrying a FK column
// that is not covered by the spec, so forgetting to add a new FK here fails
// the import loudly instead of letting an attacker-controlled zip write a raw
// UUID into it. See replayImportRows.
type tableSpec struct {
	// name is the SQL table name.
	name string
	// firstVersion and omitColumns identify additive archive tables and local-only fields.
	firstVersion int
	// requiredVersion is nonzero only for a table previously emitted under
	// an existing archive version. Between firstVersion and requiredVersion,
	// its file and count may both be absent; if present, replay both normally.
	requiredVersion int
	omitColumns     []string
	// scope is a SQL WHERE fragment with one ? placeholder for the group ID.
	// Use "" to fetch every row in the table.
	scope string
	// pkCol is the primary-key column name. "" for junction tables that have
	// no single-column PK (e.g. tag_entities).
	pkCol string
	// groupCols are columns whose values are remapped to the destination
	// group_id on import (the various "group_xxx" FK columns).
	groupCols []string
	// currencyFK is a scalar part of a composite reference to the owning group.
	currencyFK string
	// userCols are columns whose values are remapped to the importing user
	// (e.g. shared label templates).
	userCols []string
	// fkCols are immediate foreign keys: { column → target table }. The
	// import looks each value up in the id map populated by earlier table
	// inserts and substitutes the new id.
	fkCols map[string]string
	// deferCols are foreign keys whose target row may not exist yet at the
	// time this row is inserted (self-references and forward-circular refs).
	// They are nulled on insert and patched in a second pass.
	deferCols map[string]string
	// omitFromExport writes the table as an empty array instead of dumping its
	// rows. Used for per-user secrets that must not reach other group members
	// through a group-wide archive. The table stays in the spec so imports of
	// older archives and group wipes still handle it.
	omitFromExport bool
	// keepOnWipe leaves the table alone when a group is wiped for an import.
	keepOnWipe bool
	// mergeKey is a column that is unique within a group: an imported row
	// whose value the group already has is skipped.
	mergeKey string
	// beforeMerge adjusts a merged row against what the group already has.
	beforeMerge func(ctx context.Context, db sqlQuerier, dialect string, gid uuid.UUID, row map[string]any) error
}

// exportTables defines the export/import schema. Order matters: imports run
// in this order, so each table's non-deferred FK targets must already be
// present.
//
// Why every PK is remapped on import: a real "fresh server" import would
// keep original IDs, but if the user re-imports a backup into the same
// server (or a server that already received this export once), reusing PKs
// causes UNIQUE-constraint violations. Remapping always = simpler invariant.
//
// Self-referential FKs (entities.entity_children,
// entities.entity_location_entities, tags.tag_children,
// attachments.attachment_thumbnail) and forward-circular FKs
// (entity_types.entity_type_default_template,
// entity_templates.entity_template_location) live in deferCols so the first
// INSERT pass can succeed; the second pass patches them with remapped IDs.
//
// Tags precede entity templates so UUIDs in the templates' default_tag_ids
// JSON list can be remapped before the template row is inserted.
var exportTables = slices.Concat([]tableSpec{
	{
		name:         "label_templates",
		firstVersion: labelContactArchiveVersion,
		scope:        "group_label_templates = ? AND is_shared",
		pkCol:        "id",
		groupCols:    []string{"group_label_templates"},
		userCols:     []string{"owner_id"},
		// Private designs are never exported, or affected by a restore.
		// Readiness rejects existing shared templates; retaining them here
		// also avoids deleting a newly-created design on a concurrent edit.
		keepOnWipe: true,
	},
	{
		name:      "entity_types",
		scope:     "group_entity_types = ?",
		pkCol:     "id",
		groupCols: []string{"group_entity_types"},
		deferCols: map[string]string{"entity_type_default_template": "entity_templates"},
	},
	{
		name:        "tags",
		omitColumns: searchfold.DerivedColumns("tags"),
		scope:       "group_tags = ?",
		pkCol:       "id",
		groupCols:   []string{"group_tags"},
		deferCols:   map[string]string{"tag_children": "tags"},
	},
	{
		name:      "entity_templates",
		scope:     "group_entity_templates = ?",
		pkCol:     "id",
		groupCols: []string{"group_entity_templates"},
		deferCols: map[string]string{"entity_template_location": entitiesTable},
	},
	{
		name:   "template_fields",
		scope:  "entity_template_fields IN (SELECT id FROM entity_templates WHERE group_entity_templates = ?)",
		pkCol:  "id",
		fkCols: map[string]string{"entity_template_fields": "entity_templates"},
	},

	{
		name:        entitiesTable,
		omitColumns: searchfold.DerivedColumns(entitiesTable),
		scope:       "group_entities = ?",
		pkCol:       "id",
		groupCols:   []string{"group_entities"},
		fkCols:      map[string]string{"entity_type_entities": "entity_types"},
		deferCols: map[string]string{
			"entity_children":          entitiesTable,
			"entity_location_entities": entitiesTable,
		},
	},
	{
		name:        "entity_fields",
		omitColumns: searchfold.DerivedColumns("entity_fields"),
		scope:       "entity_fields IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:       "id",
		fkCols:      map[string]string{"entity_fields": entitiesTable},
	},
	{
		name:   maintenanceArchiveTable,
		scope:  "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:  "id",
		fkCols: map[string]string{"entity_id": entitiesTable},
	},
	{
		name: "attachment_categories", firstVersion: attachmentOrganizationArchiveVersion,
		scope: "group_id = ?", pkCol: "id", groupCols: []string{archiveGroupColumn},
	},
	{
		// Two-part scope: the regular attachments owned by an entity in this
		// group, PLUS the thumbnail rows those attachments point at (which
		// have entity_attachments=NULL and are linked only via
		// attachment_thumbnail on the parent). Each ? is the same gid;
		// dumpTable/wipeGroup expand based on placeholder count.
		name: attachmentsTable,
		scope: "entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?)" +
			" OR id IN (SELECT attachment_thumbnail FROM attachments" +
			" WHERE attachment_thumbnail IS NOT NULL" +
			" AND entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?))",
		pkCol:     "id",
		fkCols:    map[string]string{"entity_attachments": entitiesTable, "custom_category_id": "attachment_categories"},
		deferCols: map[string]string{"attachment_thumbnail": attachmentsTable},
	},
	{
		name: "attachment_targets", firstVersion: attachmentOrganizationArchiveVersion,
		scope: "attachment_id IN (SELECT id FROM attachments WHERE entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?))",
		pkCol: "id", fkCols: map[string]string{archiveAttachmentColumn: attachmentsTable},
	},
	{
		name:   "tag_entities",
		scope:  "tag_id IN (SELECT id FROM tags WHERE group_tags = ?)",
		fkCols: map[string]string{"tag_id": "tags", "entity_id": entitiesTable},
	},
	{
		// Notifier URLs embed each member's third-party credentials (SMTP
		// passwords, API tokens) and are only readable by their owner, while any
		// group member can create and download an export. Never export them.
		name:           "notifiers",
		scope:          garageExportGroupScope,
		pkCol:          "id",
		groupCols:      []string{archiveGroupColumn},
		userCols:       []string{"user_id"},
		omitFromExport: true,
	},
	{
		// Valuation history cannot be rebuilt, so an import only ever adds to it.
		name:        "value_snapshots",
		scope:       garageExportGroupScope,
		pkCol:       "id",
		groupCols:   []string{archiveGroupColumn},
		keepOnWipe:  true,
		mergeKey:    "date",
		beforeMerge: prepareValuePoint,
	},
	{
		name:         "vehicle_profiles",
		firstVersion: 3,
		scope:        "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:        "id",
		fkCols:       map[string]string{"entity_id": entitiesTable},
	},
	{
		name:         "garage_corrections",
		firstVersion: 2,
		scope:        "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:        "id",
		fkCols:       map[string]string{"entity_id": entitiesTable},
		omitColumns:  []string{"actor_id"},
	},
}, usageArchiveTables, serviceArchiveTables, wheelsArchiveTables, scheduleArchiveTables,
	catalogArchiveTables, appointmentArchiveTables, partsArchiveTables, ownershipArchiveTables, issueArchiveTables, captureArchiveTables, costArchiveTables, energyArchiveTables, serviceDetailsArchiveTables, cableArchiveTables, itemHistoryArchiveTables)

type GarageArchiveSettings struct {
	Enabled  bool   `json:"enabled"`
	TimeZone string `json:"timeZone"`
}

// ContactArchiveSettings contains only the public lost-item return details,
// not member identities, credentials or notification endpoints.
type ContactArchiveSettings struct {
	Message string `json:"message"`
	Details string `json:"details"`
}

// Manifest is the contents of manifest.json inside the export zip.
const (
	archiveGroupColumn      = "group_id"
	archiveAttachmentColumn = "attachment_id"
	maintenanceArchiveTable = "maintenance_entries"
)

type Manifest struct {
	CablesEnabled  bool                    `json:"cablesEnabled,omitempty"`
	SchemaVersion  int                     `json:"schemaVersion"`
	ExportedAt     time.Time               `json:"exportedAt"`
	GroupID        uuid.UUID               `json:"groupId"`
	HomeboxVersion string                  `json:"homeboxVersion,omitempty"`
	Counts         map[string]int          `json:"counts"`
	SourceCurrency string                  `json:"sourceCurrency,omitempty"`
	Garage         *GarageArchiveSettings  `json:"garage,omitempty"`
	Contact        *ContactArchiveSettings `json:"contact,omitempty"`
}

// ExportService orchestrates the export and import jobs. It is wired into
// AllServices and invoked by the pubsub workers in app/api/recurring.go.
//
// Every public method takes the requesting tenant's group id and refuses to
// operate on data that does not belong to that group.
type ExportService struct {
	db         *ent.Client
	repos      *repo.AllRepos
	bus        *eventbus.EventBus
	storage    config.Storage
	pubSubConn string
	dialect    string // "sqlite3" or config.DriverPostgres

	// topics caches the publisher topic per topic name so it is opened once
	// and reused for the lifetime of the process. Publishers must never call
	// Shutdown on these: the default mem:// driver returns a shared singleton
	// per URL, so shutting it down after one send permanently breaks every
	// later publish until restart (#1592).
	topicsMu sync.Mutex
	topics   map[string]*pubsub.Topic
}

// Enqueue creates a pending Export row for gid and publishes a job to the
// export topic. The actual zip-building happens in the worker.
func (s *ExportService) Enqueue(ctx context.Context, gid uuid.UUID) (repo.ExportOut, error) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.Enqueue")
	defer span.End()

	out, err := s.repos.Exports.Create(ctx, gid)
	if err != nil {
		return out, err
	}

	if err := s.publishExportJob(ctx, gid, out.ID); err != nil {
		resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.repos.Exports.FailPendingCollectionExport(resultCtx, gid, out.ID); err != nil && !ent.IsNotFound(err) {
			log.Err(err).Msg("export job: failed to record enqueue failure")
		}
		s.publishMutation(gid)
		return out, err
	}

	s.publishMutation(gid)
	return out, nil
}

// EnqueueImport creates a tracked import row pointing at the zip already
// staged at uploadKey and publishes a job for the worker to pick up. The
// returned row carries the ID the frontend can poll for progress.
// uploadKey must live under "{gid}/imports/" — the worker re-validates
// this before reading.
func (s *ExportService) EnqueueImport(ctx context.Context, gid uuid.UUID, userID uuid.UUID, uploadKey string, sizeBytes int64, confirmedCurrency string) (repo.ExportOut, error) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.EnqueueImport")
	defer span.End()

	row, err := s.repos.Exports.CreateImport(ctx, gid, uploadKey, sizeBytes, confirmedCurrency)
	if err != nil {
		return row, err
	}

	if err := s.publishImportJob(ctx, gid, userID, row.ID); err != nil {
		resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		failed := s.repos.Exports.FailPendingCollectionImport(resultCtx, gid, row.ID, "failed to enqueue: "+err.Error())
		if ent.IsNotFound(failed) {
			current, getErr := s.repos.Exports.Get(resultCtx, gid, row.ID)
			if getErr == nil && (current.Status == "running" || current.Status == "completed") {
				return current, nil // the worker received the message despite the send error
			}
		}
		if failed == nil {
			s.cleanupImportUpload(resultCtx, gid, uploadKey)
		} else if !ent.IsNotFound(failed) {
			log.Err(failed).Msg("import job: could not mark enqueue failure")
		}
		s.publishImportFinished(gid)
		return row, err
	}
	return row, nil
}

// IsGroupReadyForImport returns true when gid contains no user-created data
// across any table that wipeGroup will delete. Default locations, tags, and
// the lazily-created "Item"/"Location" entity_types from registration are
// tolerated — the import wipes them before restoring. Any extra rows beyond
// those seed baselines, or any presence in tables that aren't seeded
// (entity_templates, notifiers), blocks the import so a one-click restore
// can't silently destroy work.
//
// Template fields are covered by their parent templates. Inventory fields,
// attachments and maintenance are checked explicitly because starter locations
// can contain user data even in an item-free collection.
func (s *ExportService) IsGroupReadyForImport(ctx context.Context, gid uuid.UUID) (bool, error) {
	return s.isGroupReadyForImport(ctx, s.db.Sql(), gid)
}

func (s *ExportService) isGroupReadyForImport(ctx context.Context, db sqlQuerier, gid uuid.UUID) (bool, error) {
	type readinessCheck struct {
		query string
		limit int
	}
	checks := []readinessCheck{
		{"SELECT count(*) FROM entities JOIN entity_types ON entity_type_entities = entity_types.id WHERE group_entities = ? AND NOT is_location", 0},
		{"SELECT count(*) FROM entities JOIN entity_types ON entity_type_entities = entity_types.id WHERE group_entities = ? AND is_location", len(defaultLocations())},
		{"SELECT count(*) FROM tag_entities WHERE tag_id IN (SELECT id FROM tags WHERE group_tags = ?)", 0},
		{"SELECT count(*) FROM tags WHERE group_tags = ?", len(defaultTags())},
		{"SELECT count(*) FROM entity_types WHERE group_entity_types = ?", 2},
		{"SELECT count(*) FROM entity_templates WHERE group_entity_templates = ?", 0},
		{"SELECT count(*) FROM notifiers WHERE group_id = ?", 0},
		{"SELECT count(*) FROM entity_fields WHERE entity_fields IN (SELECT id FROM entities WHERE group_entities = ?)", 0},
		{"SELECT count(*) FROM attachments WHERE entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?)", 0},
		{"SELECT count(*) FROM maintenance_entries WHERE entity_id IN (SELECT id FROM entities WHERE group_entities = ?)", 0},
	}
	for _, spec := range exportTables {
		if spec.firstVersion > 1 {
			checks = append(checks, readinessCheck{
				"SELECT count(*) FROM " + quoteIdent(s.dialect, spec.name) + " WHERE " + spec.scope, 0,
			})
		}
	}
	for _, check := range checks {
		count, err := importReadinessCount(ctx, db, s.dialect, check.query, gid)
		if err != nil {
			return false, err
		}
		if count > check.limit {
			return false, nil
		}
	}
	return s.checkRestoreSeeds(ctx, db, gid)
}

// Compare the contents as well as counts. Registration may have created only
// some defaults, and migrated collections use translation keys for type names.
func (s *ExportService) checkRestoreSeeds(ctx context.Context, db sqlQuerier, gid uuid.UUID) (bool, error) {
	locations, tags := map[string]bool{}, map[string]bool{}
	for _, v := range defaultLocations() {
		locations[v.Name] = true
	}
	for _, v := range defaultTags() {
		tags[v.Name] = true
	}
	checks := []struct {
		query string
		names map[string]bool
	}{
		{`SELECT CASE WHEN is_location THEN 'location' ELSE 'item' END,
            ((is_location AND name IN ('Location','global.location')) OR (NOT is_location AND name IN ('Item','global.item')))
            AND COALESCE(description,'')='' AND COALESCE(icon,'')='' AND COALESCE(color,'')='' AND entity_type_default_template IS NULL
            FROM entity_types WHERE group_entity_types=?`, map[string]bool{"location": true, "item": true}},
		{`SELECT name, COALESCE(description,'')='' AND COALESCE(icon,'')='' AND COALESCE(color,'')=''
            AND NOT is_vehicle AND tag_children IS NULL FROM tags WHERE group_tags=?`, tags},
		{`SELECT name, COALESCE(description,'')='' AND COALESCE(notes,'')='' AND COALESCE(import_ref,'')=''
            AND quantity=1 AND asset_id=0 AND NOT insured AND NOT archived AND NOT sync_child_entity_locations
            AND entity_children IS NULL AND entity_location_entities IS NULL AND entity_type_entities IS NOT NULL
            AND COALESCE(serial_number,'')='' AND COALESCE(model_number,'')='' AND COALESCE(manufacturer,'')=''
            AND COALESCE(ai_description,'')='' AND COALESCE(product_barcode,'')=''
            AND NOT lifetime_warranty AND NOT notify_warranty_expiration AND warranty_expires IS NULL AND COALESCE(warranty_details,'')=''
            AND purchase_date IS NULL AND purchase_price=0 AND COALESCE(purchase_from,'')='' AND NOT garage_purchase_price_known
            AND estimated_market_value IS NULL AND estimated_market_value_date IS NULL AND COALESCE(estimated_market_value_justification,'')=''
            AND sold_date IS NULL AND sold_price=0 AND COALESCE(sold_to,'')='' AND COALESCE(sold_notes,'')='' AND NOT garage_sale_price_known
            AND garage_disposition_kind='' AND garage_disposition_precision='' AND garage_disposition_date='' AND garage_disposition_notes=''
            FROM entities WHERE group_entities=?`, locations},
	}
	for _, check := range checks {
		query := check.query
		if _, ok := db.(*sql.Tx); ok && s.dialect == "postgres" {
			query += " FOR UPDATE"
		}
		ok, err := checkSeedRows(ctx, db, rebindPlaceholders(query, s.dialect), gid, check.names)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func checkSeedRows(ctx context.Context, db sqlQuerier, query string, gid uuid.UUID, names map[string]bool) (bool, error) {
	rows, err := db.QueryContext(ctx, query, gid.String())
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var pristine bool
		if err := rows.Scan(&name, &pristine); err != nil {
			return false, err
		}
		if !pristine || !names[name] {
			return false, nil
		}
		delete(names, name)
	}
	return true, rows.Err()
}

func importReadinessCount(ctx context.Context, db sqlQuerier, dialect, query string, gid uuid.UUID) (int, error) {
	args := make([]any, strings.Count(query, "?"))
	for i := range args {
		args[i] = gid.String()
	}
	rows, err := db.QueryContext(ctx, rebindPlaceholders(query, dialect), args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int
	err = rows.Scan(&count)
	return count, err
}

const (
	exportPendingTimeout = 30 * time.Minute
	exportRunTimeout     = time.Hour
)

// RecoverStaleExports marks abandoned jobs failed so users can delete them
// and retry. A running job gets its full runtime plus a grace period.
func (s *ExportService) RecoverStaleExports(ctx context.Context) error {
	now := time.Now()
	jobs, err := s.repos.Exports.FailStaleCollectionExports(
		ctx, now.Add(-exportPendingTimeout), now.Add(-exportRunTimeout-5*time.Minute),
	)
	for _, job := range jobs {
		if job.Kind == "import" {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			s.cleanupImportUpload(cleanupCtx, job.GroupID, job.ArtifactPath)
			cancel()
			s.publishImportFinished(job.GroupID)
		} else {
			s.publishMutation(job.GroupID)
		}
	}
	return err
}

// RunExport is invoked by the pubsub subscriber when an export job message is
// received. It transitions the row through running → completed/failed and
// uploads the artifact to blob storage.
func (s *ExportService) RunExport(ctx context.Context, exportID, gid uuid.UUID) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.RunExport")
	defer span.End()

	// Start the deadline before claiming the row so it always expires before
	// the recovery task can make the running row deletable.
	jobCtx, cancel := context.WithTimeout(ctx, exportRunTimeout)
	defer cancel()

	if err := s.repos.Exports.ClaimCollectionExport(jobCtx, gid, exportID, collectionExportPath(gid, exportID)); err != nil {
		if !ent.IsNotFound(err) {
			log.Err(err).Stringer("export_id", exportID).Msg("export job: failed to claim")
		}
		return
	}
	s.publishMutation(gid)

	artifactPath, sizeBytes, err := s.buildArtifact(jobCtx, exportID, gid)
	resultCtx, cancelResult := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelResult()
	if err != nil {
		log.Err(err).Stringer("export_id", exportID).Msg("export job: failed")
		if err := s.repos.Exports.SetFailed(resultCtx, gid, exportID, err.Error()); err != nil {
			log.Err(err).Msg("export job: failed to mark failed")
		}
	} else if err := s.repos.Exports.SetCompleted(resultCtx, gid, exportID, artifactPath, sizeBytes); err != nil {
		log.Err(err).Msg("export job: failed to mark completed")
	}
	s.publishMutation(gid)
}

func collectionExportPath(gid, exportID uuid.UUID) string {
	return fmt.Sprintf("%s/exports/%s.zip", gid.String(), exportID.String())
}

// buildArtifact does the actual zip generation: dump every group-scoped
// table to JSON, copy attachment blobs, write manifest, upload to blob
// storage. Returns the blob key and total size.
func (s *ExportService) buildArtifact(ctx context.Context, exportID, gid uuid.UUID) (string, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, exportRunTimeout)
	defer cancel()
	tmp, err := os.CreateTemp("", fmt.Sprintf("homebox-export-%s-*.zip", exportID))
	if err != nil {
		return "", 0, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	zw := zip.NewWriter(tmp)

	mf, err := s.writeArchiveSnapshot(ctx, zw, gid)
	if err != nil {
		_ = zw.Close()
		return "", 0, err
	}

	if mf.hasCableData() {
		if err := s.repos.Exports.MarkCableArchive(ctx, gid, exportID); err != nil {
			_ = zw.Close()
			return "", 0, err
		}
	}
	// Progress writes are outside the snapshot, including on single-connection SQLite.
	_ = s.repos.Exports.SetProgress(ctx, gid, exportID, 95)
	mw, err := zw.Create(manifestFile)
	if err != nil {
		_ = zw.Close()
		return "", 0, fmt.Errorf("zip create manifest: %w", err)
	}
	if err := json.NewEncoder(mw).Encode(mf); err != nil {
		_ = zw.Close()
		return "", 0, fmt.Errorf("zip encode manifest: %w", err)
	}

	if err := zw.Close(); err != nil {
		return "", 0, fmt.Errorf("zip close: %w", err)
	}

	// Upload to blob storage.
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", 0, fmt.Errorf("seek temp: %w", err)
	}
	stat, err := tmp.Stat()
	if err != nil {
		return "", 0, fmt.Errorf("stat temp: %w", err)
	}
	size := stat.Size()
	if err := checkExportArchiveBudget(ctx, tmp, size); err != nil {
		return "", 0, fmt.Errorf("backup exceeds collection restore limits: %w", err)
	}

	artifactPath := collectionExportPath(gid, exportID)
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return "", 0, fmt.Errorf("open bucket: %w", err)
	}
	defer func() { _ = bucket.Close() }()

	bw, err := bucket.NewWriter(ctx, s.repos.Attachments.GetFullPath(artifactPath), &blob.WriterOptions{
		ContentType: "application/zip",
	})
	if err != nil {
		return "", 0, fmt.Errorf("blob writer: %w", err)
	}
	if _, err := io.Copy(bw, tmp); err != nil {
		_ = bw.Close()
		return "", 0, fmt.Errorf("blob copy: %w", err)
	}
	if err := bw.Close(); err != nil {
		return "", 0, fmt.Errorf("blob close: %w", err)
	}

	return artifactPath, size, nil
}

const storageLeaseGrace = 5 * time.Minute

func (s *ExportService) writeArchiveSnapshot(ctx context.Context, zw *zip.Writer, gid uuid.UUID) (Manifest, error) {
	deadline, _ := ctx.Deadline()
	release, err := s.repos.Attachments.PinExportAttachments(ctx, gid, deadline.Add(storageLeaseGrace))
	if err != nil {
		return Manifest{}, fmt.Errorf("pin export attachments: %w", err)
	}
	defer release()

	spool, err := os.MkdirTemp("", "homebox-export-tables-*")
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = os.RemoveAll(spool) }()
	mf, evidence, err := s.dumpArchiveSnapshot(ctx, spool, gid)
	if err != nil {
		return Manifest{}, err
	}

	for _, spec := range exportTables {
		name := spec.name + ".json"
		if err := writeZipTable(zw, spool, name); err != nil {
			return Manifest{}, fmt.Errorf("archive %s: %w", name, err)
		}
	}
	if err := s.copyAttachmentBlobs(ctx, zw, gid, evidence); err != nil {
		return Manifest{}, fmt.Errorf("copy attachments: %w", err)
	}
	return mf, nil
}

type exportEvidence struct {
	id, path, mimeType string
}

// The durable collection pin is already committed. Use a read-only snapshot
// while spooling metadata, then release even a one-connection SQLite pool
// before ZIP compression or cloud storage reads.
func (s *ExportService) dumpArchiveSnapshot(ctx context.Context, spool string, gid uuid.UUID) (Manifest, []exportEvidence, error) {
	opts := &sql.TxOptions{ReadOnly: true}
	if s.dialect == config.DriverPostgres {
		opts.Isolation = sql.LevelRepeatableRead
	}
	tx, err := s.db.Sql().BeginTx(ctx, opts)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("start export snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	settings := GarageArchiveSettings{}
	contact := ContactArchiveSettings{}
	mf := Manifest{
		SchemaVersion: ExportSchemaVersion, ExportedAt: time.Now().UTC(), GroupID: gid,
		Garage: &settings, Contact: &contact, Counts: make(map[string]int, len(exportTables)),
	}
	q := rebindPlaceholders("SELECT currency, garage_enabled, garage_time_zone, cables_enabled, COALESCE(contact_message,''), COALESCE(contact_details,'') FROM groups WHERE id = ?", s.dialect)
	if err := tx.QueryRowContext(ctx, q, gid.String()).Scan(&mf.SourceCurrency, &settings.Enabled, &settings.TimeZone, &mf.CablesEnabled, &contact.Message, &contact.Details); err != nil {
		return Manifest{}, nil, err
	}
	mf.SourceCurrency = strings.ToUpper(mf.SourceCurrency)

	var evidence []exportEvidence
	totalRows := 0
	for _, spec := range exportTables {
		rows := []map[string]any{}
		if !spec.omitFromExport {
			rows, err = dumpTable(ctx, tx, s.dialect, spec, gid)
			if err != nil {
				return Manifest{}, nil, fmt.Errorf("dump %s: %w", spec.name, err)
			}
		}
		for _, row := range rows {
			if spec.name == "label_templates" {
				// The source account ID is unnecessary; restore always assigns ownership to the importing user.
				row["owner_id"] = uuid.Nil.String()
			}
			for _, col := range spec.omitColumns {
				delete(row, col)
			}
		}
		mf.Counts[spec.name] = len(rows)
		totalRows += len(rows)
		if totalRows > maxImportRowsTotal {
			return Manifest{}, nil, fmt.Errorf("backup exceeds collection restore limit of %d total rows, measured at least %d", maxImportRowsTotal, totalRows)
		}
		if err := spoolZipTable(ctx, spool, spec.name+".json", rows); err != nil {
			return Manifest{}, nil, fmt.Errorf("spool %s: %w", spec.name, err)
		}
		if spec.name == attachmentsTable {
			evidence, err = collectExportEvidence(rows)
			if err != nil {
				return Manifest{}, nil, err
			}
		}
	}
	warnExportBudget(ctx, "total rows", uint64(totalRows), maxImportRowsTotal)
	return mf, evidence, nil
}

func spoolZipTable(ctx context.Context, spool, name string, rows []map[string]any) (err error) {
	if len(rows) > maxImportRowsPerTable {
		return fmt.Errorf("backup table exceeds collection restore limit of %d rows, measured %d", maxImportRowsPerTable, len(rows))
	}
	f, err := os.OpenFile(filepath.Join(spool, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	w := bufio.NewWriter(f)
	if err := w.WriteByte('['); err != nil {
		return err
	}
	var largestRow uint64
	tableBytes := uint64(3) // Opening bracket, closing bracket and newline.
	for index, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := json.Marshal(row)
		if err != nil {
			return err
		}
		rowBytes := uint64(len(data))
		if rowBytes > maxImportJSONRowBytes {
			return fmt.Errorf("backup row exceeds collection restore limit of %d bytes, measured %d", maxImportJSONRowBytes, rowBytes)
		}
		largestRow = max(largestRow, rowBytes)
		tableBytes += rowBytes
		if index > 0 {
			tableBytes++
			if err := w.WriteByte(','); err != nil {
				return err
			}
		}
		if tableBytes > maxImportTableBytes {
			return fmt.Errorf("backup table exceeds collection restore limit of %d bytes, measured at least %d", maxImportTableBytes, tableBytes)
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if _, err := w.WriteString("]\n"); err != nil {
		return err
	}
	warnExportBudget(ctx, name+" rows", uint64(len(rows)), maxImportRowsPerTable)
	warnExportBudget(ctx, name+" bytes", tableBytes, maxImportTableBytes)
	warnExportBudget(ctx, name+" largest row bytes", largestRow, maxImportJSONRowBytes)
	return w.Flush()
}

func checkExportArchiveBudget(ctx context.Context, r io.ReaderAt, size int64) error {
	if err := enforceZipEntryLimit(r, size, maxImportZipEntries); err != nil {
		return err
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return err
	}
	if err := enforceZipUncompressedLimit(zr, size); err != nil {
		return err
	}
	_, directorySize, entries, err := zipCentralDirectory(r, size)
	if err != nil {
		return err
	}
	var total, largest uint64
	for _, file := range zr.File {
		if file.Name == manifestFile {
			if file.UncompressedSize64 > maxImportManifestBytes {
				return fmt.Errorf("backup manifest exceeds collection restore limit of %d bytes, measured %d", maxImportManifestBytes, file.UncompressedSize64)
			}
			warnExportBudget(ctx, "manifest bytes", file.UncompressedSize64, maxImportManifestBytes)
		}
		total += file.UncompressedSize64
		largest = max(largest, file.UncompressedSize64)
	}
	warnExportBudget(ctx, "archive entries", entries, maxImportZipEntries)
	warnExportBudget(ctx, "central directory bytes", directorySize, maxImportCentralDirectoryBytes)
	warnExportBudget(ctx, "expanded archive bytes", total, importUncompressedLimit(size))
	warnExportBudget(ctx, "largest archive entry bytes", largest, maxImportEntryBytes)
	return nil
}

func warnExportBudget(ctx context.Context, budget string, used, limit uint64) {
	if used >= limit*8/10 {
		log.Warn().Ctx(ctx).Str("budget", budget).Uint64("used", used).Uint64("limit", limit).
			Msg("Collection backup is approaching a restore limit")
	}
}

func writeZipTable(zw *zip.Writer, spool, name string) error {
	f, err := os.Open(filepath.Join(spool, name))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

func collectExportEvidence(rows []map[string]any) ([]exportEvidence, error) {
	evidence := make([]exportEvidence, 0, len(rows))
	for _, row := range rows {
		mimeType, _ := row["mime_type"].(string)
		if repo.IsExternalAttachment(mimeType) {
			continue
		}
		id, err := normalizeImportUUID(row["id"])
		if err != nil {
			return nil, err
		}
		storedPath, _ := row["path"].(string)
		evidence = append(evidence, exportEvidence{id: id, path: storedPath, mimeType: mimeType})
	}
	return evidence, nil
}

// Copy the immutable original and thumbnail keys from the same row snapshot.
func (s *ExportService) copyAttachmentBlobs(ctx context.Context, zw *zip.Writer, gid uuid.UUID, evidence []exportEvidence) error {
	if len(evidence) == 0 {
		return nil
	}
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()
	for _, file := range evidence {
		if err := ctx.Err(); err != nil {
			return err
		}
		key, err := s.repos.Attachments.AttachmentBlobKey(gid, file.path, file.mimeType)
		if err != nil {
			return fmt.Errorf("read attachment %s: %w", file.id, err)
		}
		r, err := bucket.NewReader(ctx, key, nil)
		if err != nil {
			return fmt.Errorf("read attachment %s: %w", file.id, err)
		}
		w, err := zw.Create(attachmentsDir + file.id)
		if err != nil {
			_ = r.Close()
			return err
		}
		_, copyErr := io.Copy(w, r)
		if err := errors.Join(copyErr, r.Close()); err != nil {
			return fmt.Errorf("copy attachment %s: %w", file.id, err)
		}
	}
	return nil
}

// openTopic returns the long-lived publisher topic for name, opening and
// caching it on first use. The topic is reused across publishes and stays
// open for the process lifetime — see the topics field doc for why a
// per-publish Shutdown must not be reintroduced here.
func (s *ExportService) openTopic(ctx context.Context, name string) (*pubsub.Topic, error) {
	s.topicsMu.Lock()
	defer s.topicsMu.Unlock()
	if topic, ok := s.topics[name]; ok {
		return topic, nil
	}
	conn, err := utils.GenerateSubPubConn(s.pubSubConn, name)
	if err != nil {
		return nil, err
	}
	topic, err := pubsub.OpenTopic(ctx, conn)
	if err != nil {
		return nil, err
	}
	if s.topics == nil {
		s.topics = make(map[string]*pubsub.Topic)
	}
	s.topics[name] = topic
	return topic, nil
}

// Shutdown flushes and closes every cached publisher topic. It is called
// once from the app's graceful-shutdown path; publishes after Shutdown
// would reopen topics, so it must only run at service teardown.
func (s *ExportService) Shutdown(ctx context.Context) error {
	s.topicsMu.Lock()
	defer s.topicsMu.Unlock()
	var errs []error
	for name, topic := range s.topics {
		if err := topic.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown topic %q: %w", name, err))
		}
	}
	s.topics = nil
	return errors.Join(errs...)
}

// publishExportJob sends a message on the export topic.
func (s *ExportService) publishExportJob(ctx context.Context, gid, exportID uuid.UUID) error {
	topic, err := s.openTopic(ctx, TopicCollectionExport)
	if err != nil {
		return err
	}
	return topic.Send(ctx, &pubsub.Message{
		Body: []byte("collection_export:" + exportID.String()),
		Metadata: map[string]string{
			archiveGroupColumn: gid.String(),
			"export_id":        exportID.String(),
		},
	})
}

// publishImportJob sends a message on the import topic. The worker loads
// the tracked import row by importID, reads the staged upload from blob
// storage at the row's artifact_path, unzips, restores into the group
// identified by gid, then deletes the staged upload.
func (s *ExportService) publishImportJob(ctx context.Context, gid, userID, importID uuid.UUID) error {
	topic, err := s.openTopic(ctx, TopicCollectionImport)
	if err != nil {
		return err
	}
	return topic.Send(ctx, &pubsub.Message{
		Body: []byte("collection_import:" + gid.String()),
		Metadata: map[string]string{
			archiveGroupColumn: gid.String(),
			"user_id":          userID.String(),
			"import_id":        importID.String(),
		},
	})
}

func (s *ExportService) publishMutation(gid uuid.UUID) {
	if s.bus != nil {
		s.bus.Publish(eventbus.EventExportMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

// dumpTable runs SELECT * for spec.scope and returns each row as a JSON-
// friendly map. UUIDs and JSON-blob columns come back from sqlite as []byte;
// we coerce to string here so json.Marshal does the right thing.
//
// Scope clauses may contain multiple ? placeholders (e.g. for an OR-of-
// subqueries). Each placeholder is filled with the same gid — none of the
// existing scopes need to vary by placeholder.
func dumpTable(ctx context.Context, db sqlQuerier, dialect string, spec tableSpec, gid uuid.UUID) ([]map[string]any, error) {
	q := "SELECT * FROM " + spec.name
	var args []any
	if spec.scope != "" {
		q += " WHERE " + rebindPlaceholders(spec.scope, dialect)
		for i := 0; i < strings.Count(spec.scope, "?"); i++ {
			args = append(args, gid.String())
		}
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	out := make([]map[string]any, 0)
	for rows.Next() {
		if len(out) == maxImportRowsPerTable {
			return nil, fmt.Errorf("backup table exceeds collection restore limit of %d rows, measured at least %d", maxImportRowsPerTable, len(out)+1)
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = normalizeScan(vals[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// normalizeScan converts driver-returned values into JSON-marshallable
// shapes. The two big ones: []byte (UUIDs and JSON blobs in sqlite) becomes
// string, and time.Time stays as time.Time so json.Marshal renders RFC3339.
func normalizeScan(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC()
	default:
		return v
	}
}

// rebindPlaceholders rewrites "?" to "$1", "$2", … for postgres. SQLite uses
// "?" natively. Assumes scope clauses use a single placeholder per occurrence.
func rebindPlaceholders(s, dialect string) string {
	if dialect != config.DriverPostgres {
		return s
	}
	var b strings.Builder
	n := 0
	for _, ch := range s {
		if ch == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// =============================================================================
// Import path
// =============================================================================

// RunImport is invoked by the pubsub subscriber when an import job message
// is received. It loads the tracked import row, validates the staged
// upload, asserts the destination group is empty, and replays every row.
// Status/progress on the row drives the polling UI on the frontend.
func (s *ExportService) RunImport(ctx context.Context, gid, userID, importID uuid.UUID) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.RunImport")
	defer span.End()

	row, err := s.repos.Exports.Get(ctx, gid, importID)
	if err != nil {
		log.Err(err).Stringer("import_id", importID).Stringer("gid", gid).Msg("import job: row not found or wrong group")
		return
	}
	if row.Kind != "import" {
		log.Error().Stringer("import_id", importID).Str("kind", row.Kind).Msg("import job: row is not an import, refusing")
		return
	}
	if row.Status != "pending" {
		log.Warn().Stringer("import_id", importID).Str("status", row.Status).Msg("import job: not pending, skipping")
		return
	}
	uploadKey := row.ArtifactPath

	// Hard scope check: refuse anything that doesn't live under the caller's
	// group prefix. Defence in depth — the handler already enforced this.
	if _, ok := repo.CollectionArtifactPath(gid, "import", uploadKey); !ok {
		log.Error().Str("upload_key", uploadKey).Stringer("gid", gid).Msg("import job: upload key outside group prefix, refusing")
		_ = s.repos.Exports.SetFailed(ctx, gid, importID, "upload outside group prefix")
		s.publishImportFinished(gid)
		return
	}

	// Start the deadline before claiming so recovery cannot expire the live job.
	jobCtx, cancel := context.WithTimeout(ctx, exportRunTimeout)
	defer cancel()
	if err := s.repos.Exports.SetRunning(jobCtx, gid, importID); err != nil {
		log.Err(err).Stringer("import_id", importID).Msg("import job: failed to mark running")
		return
	}
	s.publishImportFinished(gid)

	err = s.runImport(jobCtx, gid, userID, importID, uploadKey)
	resultCtx, cancelResult := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelResult()
	if err != nil {
		log.Err(err).Stringer("gid", gid).Msg("import job: failed")
		if markErr := s.repos.Exports.SetFailed(resultCtx, gid, importID, err.Error()); markErr != nil && !ent.IsNotFound(markErr) {
			log.Err(markErr).Msg("import job: failed to mark failed")
		}
	}

	// Cleanup and status writes must survive cancellation of the worker's
	// request context. A durable reservation also permits retry after crash.
	s.cleanupImportUpload(resultCtx, gid, uploadKey)

	s.publishImportFinished(gid)
}

func (s *ExportService) runImport(ctx context.Context, gid, userID, importID uuid.UUID, uploadKey string) error {
	ctx, cancel := context.WithTimeout(ctx, exportRunTimeout)
	defer cancel()

	// setProgress is best-effort: a failed status update is logged but never
	// aborts the import itself — progress is observability, not correctness.
	setProgress := func(pct int) {
		if err := s.repos.Exports.SetProgress(ctx, gid, importID, pct); err != nil {
			log.Warn().Err(err).Stringer("import_id", importID).Int("pct", pct).Msg("import job: failed to update progress")
		}
		s.publishImportFinished(gid)
	}

	// Precondition: no items (non-location entities) in this group. Default
	// seeded locations/tags/entity_types are fine; we wipe them below before
	// restoring.
	ready, err := s.IsGroupReadyForImport(ctx, gid)
	if err != nil {
		return fmt.Errorf("import precondition: %w", err)
	}
	if !ready {
		return errors.New("import requires an empty collection or untouched defaults")
	}

	// Stream the upload to a temp file so we can use archive/zip's seek API.
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return fmt.Errorf("open bucket: %w", err)
	}
	defer func() { _ = bucket.Close() }()

	r, err := bucket.NewReader(ctx, s.repos.Attachments.GetFullPath(uploadKey), nil)
	if err != nil {
		return fmt.Errorf("open upload: %w", err)
	}
	defer func() { _ = r.Close() }()

	tmp, err := os.CreateTemp("", "homebox-import-*.zip")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	size, err := io.Copy(tmp, r)
	if err != nil {
		return fmt.Errorf("download upload: %w", err)
	}
	if err := enforceZipEntryLimit(tmp, size, maxImportZipEntries); err != nil {
		return err
	}

	zr, err := zip.NewReader(tmp, size)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}

	if err := enforceZipUncompressedLimit(zr, size); err != nil {
		return err
	}
	readBudget := newImportReadBudget(importUncompressedLimit(size))

	mf, err := readManifest(zr, readBudget)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	if err := validateImportManifest(zr, mf); err != nil {
		return err
	}

	setProgress(5)

	if err := s.restoreArchive(ctx, bucket, zr, readBudget, gid, userID, importID, mf); err != nil {
		return err
	}

	if s.bus != nil {
		s.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: gid})
		s.bus.Publish(eventbus.EventTagMutation, eventbus.GroupMutationEvent{GID: gid})
	}
	return nil
}

func (s *ExportService) restoreArchive(ctx context.Context, bucket *blob.Bucket, zr *zip.Reader, readBudget *importReadBudget, gid, userID, importID uuid.UUID, mf Manifest) error {
	if _, _, err := s.checkRestoreDestination(ctx, s.db.Sql(), gid, importID, mf, false); err != nil {
		return err
	}
	plan, err := planAttachmentRestore(zr, readBudget, mf, gid)
	if err != nil {
		return err
	}
	spool, err := os.MkdirTemp("", "homebox-import-tables-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(spool) }()
	if err := spoolRestoreTables(ctx, spool, zr, readBudget, mf, len(plan.rows)); err != nil {
		return err
	}

	if err := validateAttachmentOrganizationArchive(spool, mf, plan.rows); err != nil {
		return err
	}
	release, err := s.stageAttachmentRestore(ctx, bucket, readBudget, plan.files)
	if err != nil {
		return err
	}
	defer release()

	// The durable staged keys are ready. Hold the writer only for the
	// destination checks, row replay and commit.
	tx, err := s.db.Sql().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin import tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := repo.LockAttachmentStorage(ctx, tx, s.dialect); err != nil {
		return err
	}

	currency, garage, err := s.checkRestoreDestination(ctx, tx, gid, importID, mf, true)
	if err != nil {
		return err
	}

	ready, err := s.isGroupReadyForImport(ctx, tx, gid)
	if err != nil {
		return fmt.Errorf("recheck destination collection: %w", err)
	}
	if !ready {
		return errors.New("import requires a collection with no user-created inventory or Garage history")
	}
	if err := wipeGroup(ctx, tx, s.dialect, gid); err != nil {
		return fmt.Errorf("wipe before import: %w", err)
	}

	q := rebindPlaceholders("DELETE FROM garage_command_receipts WHERE group_id = ?", s.dialect)
	if _, err := tx.ExecContext(ctx, q, gid.String()); err != nil {
		return err
	}

	q = rebindPlaceholders("DELETE FROM cable_receipts WHERE group_id = ?", s.dialect)
	if _, err := tx.ExecContext(ctx, q, gid.String()); err != nil {
		return err
	}
	q = rebindPlaceholders("UPDATE groups SET cables_enabled = ?, currency = ?, garage_enabled = ?, garage_time_zone = ?, garage_effects_paused = ? WHERE id = ?", s.dialect)
	if _, err := tx.ExecContext(ctx, q, mf.SchemaVersion >= cableArchiveVersion && mf.CablesEnabled, currency, garage.Enabled, garage.TimeZone, true, gid.String()); err != nil {
		return err
	}
	// Older backups omitted contact information: keep the destination's
	// existing settings when restoring one of those archives.
	if mf.SchemaVersion >= labelContactArchiveVersion && mf.Contact != nil {
		q = rebindPlaceholders("UPDATE groups SET contact_message = ?, contact_details = ? WHERE id = ?", s.dialect)
		if _, err := tx.ExecContext(ctx, q, mf.Contact.Message, mf.Contact.Details, gid.String()); err != nil {
			return err
		}
	}
	if err := s.replayImportRows(ctx, tx, spool, gid, userID, currency, mf, plan.rows); err != nil {
		return err
	}
	if err := pruneRestoredAttachmentPreferences(ctx, tx, s.dialect, gid); err != nil {
		return err
	}
	if err := s.validateRestoredInventory(ctx, tx, gid, mf); err != nil {
		return err
	}

	// Completion and restored inventory must survive or roll back together.
	q = rebindPlaceholders("UPDATE exports SET status = 'completed', progress = 100, updated_at = ? WHERE id = ? AND group_id = ? AND status = 'running'", s.dialect)
	result, err := tx.ExecContext(ctx, q, time.Now().UTC(), importID.String(), gid.String())
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errors.New("restore job is no longer running"), err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	return nil
}

func (s *ExportService) finishGarageRestore(ctx context.Context, tx *sql.Tx, gid uuid.UUID, version int) error {
	if version >= usageArchiveVersion {
		if err := repo.ValidateRestoredUsage(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore usage history: %w", err)
		}
	}
	if version >= serviceArchiveVersion {
		if err := repo.ValidateRestoredService(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore service history: %w", err)
		}
	}
	if version >= scheduleArchiveVersion {
		if err := repo.ValidateRestoredSchedules(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore service schedules: %w", err)
		}
	}
	if version >= catalogArchiveVersion {
		if err := repo.ValidateRestoredCatalog(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore maintenance catalog: %w", err)
		}
	}
	if version >= appointmentArchiveVersion {
		if err := repo.ValidateRestoredAppointments(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore service appointments: %w", err)
		}
	}
	if err := validateRestoredCapture(ctx, tx, s.dialect, gid); err != nil {
		return fmt.Errorf("restore capture provenance: %w", err)
	}
	if err := validateRestoredDispositions(ctx, tx, s.dialect, gid); err != nil {
		return fmt.Errorf("restore vehicle dispositions: %w", err)
	}
	if version >= costArchiveVersion {
		if err := repo.ValidateRestoredOwnershipCosts(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore ownership costs: %w", err)
		}
	}
	if version >= energyArchiveVersion {
		if err := repo.ValidateRestoredEnergy(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore energy: %w", err)
		}
	}
	if err := repo.MarkRestoredReminderReview(ctx, tx, s.dialect, gid, time.Now().UTC()); err != nil {
		return fmt.Errorf("pause restored reminders: %w", err)
	}

	return nil
}

type sqlRowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *ExportService) checkRestoreDestination(ctx context.Context, db sqlRowQuerier, gid, importID uuid.UUID, mf Manifest, lockGroup bool) (string, repo.GarageSettings, error) {
	var destinationCurrency string
	q := rebindPlaceholders("SELECT currency FROM groups WHERE id = ?", s.dialect)
	if lockGroup && s.dialect == config.DriverPostgres {
		q += " FOR UPDATE"
	}
	if err := db.QueryRowContext(ctx, q, gid.String()).Scan(&destinationCurrency); err != nil {
		return "", repo.GarageSettings{}, err
	}
	var confirmedCurrency string
	var allowed bool
	q = rebindPlaceholders("SELECT confirmed_import_currency,allow_cable_import FROM exports WHERE id = ? AND group_id = ? AND kind = 'import' AND status = 'running'", s.dialect)
	if err := db.QueryRowContext(ctx, q, importID.String(), gid.String()).Scan(&confirmedCurrency, &allowed); err != nil {
		return "", repo.GarageSettings{}, fmt.Errorf("recheck running restore job: %w", err)
	}
	if mf.hasCableData() && !allowed {
		return "", repo.GarageSettings{}, repo.ErrCableAccess
	}
	currency, garage, err := restoreCollectionSettings(mf, destinationCurrency, confirmedCurrency)
	if err != nil {
		return "", repo.GarageSettings{}, err
	}
	if !strings.EqualFold(currency, destinationCurrency) {
		if err := checkRestoreCurrencyHistory(ctx, db, s.dialect, gid, destinationCurrency); err != nil {
			return "", repo.GarageSettings{}, err
		}
	}
	return currency, garage, nil
}

func checkRestoreCurrencyHistory(ctx context.Context, db sqlRowQuerier, dialect string, gid uuid.UUID, currency string) error {
	q := rebindPlaceholders("SELECT EXISTS (SELECT 1 FROM value_snapshots WHERE group_id = ?)", dialect)
	var hasHistory bool
	if err := db.QueryRowContext(ctx, q, gid.String()).Scan(&hasHistory); err != nil {
		return err
	}
	if hasHistory {
		return fmt.Errorf("destination has valuation history in %s; restore into a collection without valuation history to change currency", strings.ToUpper(currency))
	}
	return nil
}

func validateImportManifest(zr *zip.Reader, mf Manifest) error {
	if mf.SchemaVersion < 1 || mf.SchemaVersion > ExportSchemaVersion {
		return fmt.Errorf("unsupported archive version %d (this server reads versions 1–%d)", mf.SchemaVersion, ExportSchemaVersion)
	}
	if mf.GroupID == uuid.Nil {
		return errors.New("archive source collection is missing")
	}
	if mf.SchemaVersion == 1 {
		for _, spec := range exportTables {
			if spec.firstVersion > 1 {
				for _, f := range zr.File {
					if f.Name == spec.name+".json" {
						return fmt.Errorf("table %s requires archive version %d", spec.name, spec.firstVersion)
					}
				}
			}
		}
	}
	if mf.SchemaVersion >= labelContactArchiveVersion && mf.Contact == nil {
		return errors.New("archive is missing collection contact settings")
	}
	if mf.SchemaVersion >= 2 {
		if mf.Garage == nil || strings.TrimSpace(mf.SourceCurrency) == "" {
			return errors.New("archive is missing its collection settings or source currency")
		}
		if err := repo.ValidateGarageTimeZone(mf.Garage.TimeZone); err != nil {
			return err
		}
		if err := validateArchiveLayout(zr, mf); err != nil {
			return err
		}
	}
	return nil
}

func restoreCollectionSettings(mf Manifest, destination, confirmed string) (string, repo.GarageSettings, error) {
	if mf.SchemaVersion == 1 {
		if !strings.EqualFold(destination, confirmed) {
			return "", repo.GarageSettings{}, fmt.Errorf("version 1 archives have no currency metadata; confirm destination currency %s", strings.ToUpper(destination))
		}
		return destination, repo.GarageSettings{TimeZone: "UTC"}, nil
	}
	if !strings.EqualFold(destination, mf.SourceCurrency) && !strings.EqualFold(confirmed, mf.SourceCurrency) {
		return "", repo.GarageSettings{}, fmt.Errorf("archive currency %s differs from destination currency %s; confirm changing the empty collection to %s", mf.SourceCurrency, strings.ToUpper(destination), mf.SourceCurrency)
	}
	return strings.ToLower(mf.SourceCurrency), repo.GarageSettings{Enabled: mf.Garage.Enabled, TimeZone: mf.Garage.TimeZone}, nil
}

// includesArchiveTable is shared by layout validation, spooling and replay so
// a present legacy table cannot pass validation and then silently be dropped.
func (spec tableSpec) includesArchiveTable(mf Manifest) bool {
	if mf.SchemaVersion < spec.firstVersion {
		return false
	}
	if spec.requiredVersion > mf.SchemaVersion {
		_, present := mf.Counts[spec.name]
		return present
	}
	return true
}

func validateArchiveLayout(zr *zip.Reader, mf Manifest) error {
	files := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		if files[f.Name] {
			return fmt.Errorf("duplicate archive entry %q", f.Name)
		}
		files[f.Name] = true
	}
	expected := 0
	for _, spec := range exportTables {
		if !spec.includesArchiveTable(mf) {
			if files[spec.name+".json"] {
				if spec.firstVersion > mf.SchemaVersion {
					return fmt.Errorf("table %s requires archive version %d", spec.name, spec.firstVersion)
				}
				return fmt.Errorf("archive is missing table %s or its row count", spec.name)
			}
			continue
		}
		expected++
		n, ok := mf.Counts[spec.name]
		if !ok || n < 0 || !files[spec.name+".json"] {
			return fmt.Errorf("archive is missing table %s or its row count", spec.name)
		}
	}
	if len(mf.Counts) != expected {
		return errors.New("archive has an unexpected table list")
	}
	return nil
}

func checkRestoredVehicleItems(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	q := rebindPlaceholders(`SELECT count(*) FROM vehicle_profiles
		JOIN entities ON entity_id = entities.id
		JOIN entity_types ON entity_type_entities = entity_types.id
		WHERE group_entities = ? AND (quantity <> 1 OR is_location)`, dialect)
	var invalid int
	if err := tx.QueryRowContext(ctx, q, gid.String()).Scan(&invalid); err != nil {
		return err
	}
	if invalid > 0 {
		return repo.ErrVehicleIneligible
	}
	return nil
}

func checkRestoredReferences(ctx context.Context, tx *sql.Tx, dbDialect string) error {
	if dbDialect == config.DriverPostgres {
		_, err := tx.ExecContext(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		return errors.New("restored archive violates a foreign key")
	}
	return rows.Err()
}

func (s *ExportService) restoreBlob(ctx context.Context, bucket *blob.Bucket, budget *importReadBudget, f *zip.File, key, mimeType string, digest io.Writer) (int64, error) {
	zf, err := budget.open(f, maxImportEntryBytes)
	if err != nil {
		return 0, err
	}
	defer func() { _ = zf.Close() }()
	writeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	w, err := bucket.NewWriter(writeCtx, s.repos.Attachments.GetFullPath(key), &blob.WriterOptions{ContentType: mimeType})
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(io.MultiWriter(w, digest), zf)
	if err != nil {
		cancel()
		_ = w.Close()
		return 0, err
	}
	return size, w.Close()
}

// deleteUpload removes the staged import zip from blob storage.
func (s *ExportService) cleanupImportUpload(ctx context.Context, gid uuid.UUID, uploadKey string) {
	key, ok := repo.CollectionArtifactPath(gid, "import", uploadKey)
	if !ok {
		return
	}
	if err := s.deleteUpload(ctx, key); err != nil {
		log.Warn().Err(err).Str("upload_key", key).Msg("import job: failed to clean staging upload")
	}
	if err := s.repos.Attachments.FinishStagedFiles(ctx, []string{key}); err != nil {
		log.Warn().Err(err).Msg("import job: could not expedite cleanup retry")
	}
}

func (s *ExportService) deleteUpload(ctx context.Context, uploadKey string) error {
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()
	err = bucket.Delete(ctx, s.repos.Attachments.GetFullPath(uploadKey))
	if gcerrors.Code(err) == gcerrors.NotFound {
		return nil
	}
	return err
}

func (s *ExportService) publishImportFinished(gid uuid.UUID) {
	if s.bus != nil {
		s.bus.Publish(eventbus.EventImportMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

// readManifest pulls and parses manifest.json out of the zip under the same
// actual-byte budget used for tables and attachment blobs.
func readManifest(zr *zip.Reader, readBudget *importReadBudget) (Manifest, error) {
	var mf Manifest
	for _, f := range zr.File {
		if f.Name != manifestFile {
			continue
		}
		r, err := readBudget.open(f, maxImportManifestBytes)
		if err != nil {
			return mf, err
		}
		defer func() { _ = r.Close() }()
		type manifestFields Manifest
		wire := struct {
			*manifestFields
			ExportedAt json.RawMessage `json:"exportedAt"`
		}{manifestFields: (*manifestFields)(&mf)}
		dec := json.NewDecoder(r)
		if err := dec.Decode(&wire); err != nil {
			return mf, err
		}
		if err := requireJSONEOF(dec); err != nil {
			return mf, err
		}
		if len(wire.ExportedAt) != 0 {
			if err := json.Unmarshal(wire.ExportedAt, &mf.ExportedAt); err != nil {
				if mf.SchemaVersion >= maintenanceCostArchiveVersion {
					return mf, err
				}
				mf.ExportedAt = time.Time{}
			}
		}
		return mf, nil
	}
	return mf, errors.New("manifest.json missing from zip")
}

// forEachTableJSON streams one table row at a time, tolerating an absent table
// for forward compatibility. A row is captured as bounded raw JSON before it
// is decoded, preventing nested structures from multiplying memory use.
func forEachTableJSON(zr *zip.Reader, readBudget *importReadBudget, name string, fn func(map[string]any) error) (int, error) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		r, err := readBudget.open(f, maxImportTableBytes)
		if err != nil {
			return 0, err
		}
		defer func() { _ = r.Close() }()

		rowReader := newBoundedJSONReader(r, maxImportJSONRowBytes)
		dec := json.NewDecoder(rowReader)
		start, err := dec.Token()
		if err != nil {
			return 0, err
		}
		if delim, ok := start.(json.Delim); !ok || delim != '[' {
			return 0, errors.New("table JSON must be an array")
		}

		count := 0
		for dec.More() {
			if count >= maxImportRowsPerTable {
				return count, fmt.Errorf("table row count exceeds limit %d", maxImportRowsPerTable)
			}
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return count, err
			}
			if len(raw) > maxImportJSONRowBytes {
				return count, fmt.Errorf("table row exceeds limit %d bytes", maxImportJSONRowBytes)
			}
			row, err := decodeImportRow(raw)
			if err != nil {
				return count, err
			}
			if err := fn(row); err != nil {
				return count, err
			}
			count++
			rowReader.reset()
		}
		end, err := dec.Token()
		if err != nil {
			return count, err
		}
		if delim, ok := end.(json.Delim); !ok || delim != ']' {
			return count, errors.New("table JSON array is not closed")
		}
		if err := requireJSONEOF(dec); err != nil {
			return count, err
		}
		return count, nil
	}
	return 0, nil
}

// decodeImportRow accepts exactly the shape emitted by dumpTable: an object
// whose column values are JSON scalars. JSON-valued database columns are
// exported as strings, so nested arrays or objects are never needed and are
// rejected before recursive decoding can amplify attacker-controlled input.
func decodeImportRow(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("table row must be an object")
	}

	encoded := make(map[string]json.RawMessage)
	if err := json.Unmarshal(trimmed, &encoded); err != nil {
		return nil, err
	}
	row := make(map[string]any, len(encoded))
	for column, valueJSON := range encoded {
		valueJSON = bytes.TrimSpace(valueJSON)
		if len(valueJSON) == 0 {
			return nil, fmt.Errorf("column %q has an empty JSON value", column)
		}
		if valueJSON[0] == '{' || valueJSON[0] == '[' {
			return nil, fmt.Errorf("column %q contains nested JSON", column)
		}
		var value any
		decoder := json.NewDecoder(bytes.NewReader(valueJSON))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode column %q: %w", column, err)
		}
		row[column] = value
	}
	return row, nil
}

func requireJSONEOF(dec *json.Decoder) error {
	var trailing json.RawMessage
	err := dec.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("unexpected data after JSON value")
}

const maxJSONDecoderReadChunk = 4 << 10

// boundedJSONReader stops json.Decoder while it is still scanning an
// oversized row. Decoder may read one small chunk ahead into the next row;
// the explicit RawMessage length check remains the authoritative row limit.
type boundedJSONReader struct {
	r         io.Reader
	limit     int
	remaining int
}

func newBoundedJSONReader(r io.Reader, limit int) *boundedJSONReader {
	b := &boundedJSONReader{r: r, limit: limit}
	b.reset()
	return b
}

func (r *boundedJSONReader) reset() {
	r.remaining = r.limit + maxJSONDecoderReadChunk
}

func (r *boundedJSONReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, fmt.Errorf("table row exceeds limit %d bytes", r.limit)
	}
	if len(p) > maxJSONDecoderReadChunk {
		p = p[:maxJSONDecoderReadChunk]
	}
	if len(p) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.r.Read(p)
	r.remaining -= n
	return n, err
}

// sqlExecer is the minimal interface used by the import path so the same
// helpers work against a *sql.DB (auto-commit) and a *sql.Tx (transactional
// import). Both stdlib types implement ExecContext with this signature.
type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// sqlQuerier is the read-side counterpart of sqlExecer, used to introspect the
// destination schema before replaying rows into it.
type sqlQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// sqlExecQuerier can both read and write, as a transaction can.
type sqlExecQuerier interface {
	sqlExecer
	sqlQuerier
}

// boolColumns returns the columns of table that the destination database
// stores as booleans.
//
// Exports are portable across engines and sqlite has no native boolean type:
// it returns int64 0/1 for a BOOLEAN column, which marshals to JSON as 0/1 and
// unmarshals back into a float64. Handing that number to a postgres bool
// column fails outright ("unable to encode 0 into binary format for bool
// (OID 16)"), so a sqlite-sourced backup could never be restored into
// postgres. Normalizing on the import side rather than in the dump means the
// export zips users already hold are repaired too.
func boolColumns(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]struct{}, error) {
	if !isValidSQLIdent(table) {
		return nil, fmt.Errorf("invalid table identifier %q", table)
	}

	query := `SELECT name FROM pragma_table_info(?) WHERE lower(type) IN ('bool', 'boolean')`
	if dialect == config.DriverPostgres {
		query = `SELECT column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND data_type = 'boolean'`
	}

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
		}
		cols[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
	}
	return cols, nil
}

// tableColumns returns the names of every column of table on the destination
// database. The import only accepts row keys that match one of them exactly; see
// rejectUnknownColumns.
func tableColumns(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]struct{}, error) {
	if !isValidSQLIdent(table) {
		return nil, fmt.Errorf("invalid table identifier %q", table)
	}

	query := `SELECT name FROM pragma_table_info(?)`
	if dialect == "postgres" {
		query = `SELECT column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1`
	}

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, fmt.Errorf("introspect columns on %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("introspect columns on %q: %w", table, err)
		}
		cols[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("introspect columns on %q: %w", table, err)
	}
	return cols, nil
}

// rejectUnknownColumns fails if row carries a key that is not byte-for-byte the
// name of a column in dbCols.
//
// Every other import check (FK remapping, group/user reassignment, attachment
// path validation) looks columns up by their exact name, but SQLite resolves
// column names case-insensitively. Without this check a key such as "PATH" or
// "Group_Entities" skips all of them and is still written to the real column.
// It also refuses SQLite's implicit rowid aliases, which are not listed columns.
func rejectUnknownColumns(row map[string]any, table string, dbCols map[string]struct{}) error {
	for col := range row {
		if _, ok := dbCols[col]; !ok {
			return fmt.Errorf("insert %s: unknown column %q", table, col)
		}
	}
	return nil
}

// fkColumns returns the columns of table that participate in a foreign-key
// constraint on the destination database. The import uses this to make sure
// every FK column a row carries is one the tableSpec knows how to remap; see
// rejectUnmappedFKColumns.
func fkColumns(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]struct{}, error) {
	if !isValidSQLIdent(table) {
		return nil, fmt.Errorf("invalid table identifier %q", table)
	}

	query := `SELECT "from" FROM pragma_foreign_key_list(?)`
	if dialect == config.DriverPostgres {
		query = `SELECT kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
			  ON kcu.constraint_name = tc.constraint_name
			 AND kcu.constraint_schema = tc.constraint_schema
			 AND kcu.table_name = tc.table_name
			WHERE tc.constraint_type = 'FOREIGN KEY'
			  AND tc.table_schema = current_schema()
			  AND tc.table_name = $1`
	}

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
		}
		cols[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
	}
	return cols, nil
}

// rejectUnmappedFKColumns fails if row carries a non-null value in a
// foreign-key column that the tableSpec does not remap. insertRow turns
// every JSON key into a column, so without this check a crafted archive
// could set e.g. entities.entity_location_entities to a UUID owned by
// another group and the id-only FK constraint would accept it.
func rejectUnmappedFKColumns(row map[string]any, table string, dbFKCols, knownFKCols map[string]struct{}) error {
	for col := range dbFKCols {
		if _, known := knownFKCols[col]; known {
			continue
		}
		v, present := row[col]
		if !present || v == nil || v == "" {
			continue
		}
		return fmt.Errorf("insert %s: foreign key column %q is not supported by this import and cannot be set", table, col)
	}
	return nil
}

// coerceBoolColumns rewrites the boolean-typed entries of row in place so the
// driver is handed a real bool regardless of how the source engine encoded it.
func coerceBoolColumns(row map[string]any, boolCols map[string]struct{}) error {
	for col := range boolCols {
		v, ok := row[col]
		if !ok || v == nil {
			continue
		}
		b, err := valueToBool(v)
		if err != nil {
			return fmt.Errorf("column %q: %w", col, err)
		}
		row[col] = b
	}
	return nil
}

// valueToBool converts a JSON-decoded export value into a bool. Numbers follow
// the sqlite convention (0 false, anything else true); strings cover engines
// and hand-edited exports that render booleans as "true"/"f"/"1".
func valueToBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case float64:
		return x != 0, nil
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return false, fmt.Errorf("cannot interpret %q as a boolean", x.String())
		}
		return f != 0, nil
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(x))
		if err != nil {
			return false, fmt.Errorf("cannot interpret %q as a boolean", x)
		}
		return b, nil
	default:
		return false, fmt.Errorf("cannot interpret %T as a boolean", v)
	}
}

// insertImportRow inserts one archive row, skipping it when spec merges and the
// group already has one with the same mergeKey value.
func insertImportRow(ctx context.Context, db sqlExecQuerier, dialect string, spec tableSpec, gid uuid.UUID, row map[string]any) error {
	if spec.mergeKey != "" {
		exists, err := rowExists(ctx, db, dialect, spec, gid, row[spec.mergeKey])
		if err != nil || exists {
			return err
		}
	}
	if spec.beforeMerge != nil {
		if err := spec.beforeMerge(ctx, db, dialect, gid, row); err != nil {
			return err
		}
	}
	return insertRow(ctx, db, dialect, spec.name, row)
}

// prepareValuePoint completes a history point from an archive made before
// totals included purchase prices, as the migration does for stored ones. It
// also makes an automatic point a fixed one when the group already has an
// automatic point of the same rule that month. The daily task updates only one,
// so a second would be left looking live.
func prepareValuePoint(ctx context.Context, db sqlQuerier, dialect string, gid uuid.UUID, row map[string]any) error {
	withPrices := row["includes_purchase_prices"] == true
	row["includes_purchase_prices"] = withPrices
	if row["automatic"] != true {
		return nil
	}
	if _, ok := row["estimated"]; !ok && !withPrices {
		row["estimated"] = row["total"]
	}
	date, _ := row["date"].(string)
	if len(date) < len("2006-01") {
		return nil
	}
	q := "SELECT 1 FROM value_snapshots WHERE group_id = " + placeholder(dialect, 1) +
		" AND automatic = " + placeholder(dialect, 2) +
		" AND date LIKE " + placeholder(dialect, 3) +
		" AND includes_purchase_prices = " + placeholder(dialect, 4)
	rows, err := db.QueryContext(ctx, q, gid.String(), true, date[:len("2006-01")]+"-%", withPrices)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		row["automatic"] = false
	}
	return rows.Err()
}

// rowExists reports whether the group already has a row in spec's table with
// this mergeKey value.
func rowExists(ctx context.Context, db sqlQuerier, dialect string, spec tableSpec, gid uuid.UUID, value any) (bool, error) {
	// Table and column names come from exportTables, never from the archive.
	q := "SELECT 1 FROM " + quoteIdent(dialect, spec.name) +
		" WHERE " + quoteIdent(dialect, spec.groupCols[0]) + " = " + placeholder(dialect, 1) +
		" AND " + quoteIdent(dialect, spec.mergeKey) + " = " + placeholder(dialect, 2)
	rows, err := db.QueryContext(ctx, q, gid.String(), value)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	found := rows.Next()
	return found, rows.Err()
}

// insertRow builds and runs an INSERT for one row's worth of column-value
// pairs. Self-maintaining: every JSON key becomes a column.
func insertRow(ctx context.Context, db sqlExecer, dialect, table string, row map[string]any) error {
	if len(row) == 0 {
		return nil
	}
	// Reject any attacker-shaped identifiers before they reach the SQL
	// builder. Column names flow from JSON keys in an attacker-controlled
	// zip; quoteIdent also escapes embedded quotes, but rejecting up front
	// gives a clear error and keeps the SQL we generate trivial to audit.
	if !isValidSQLIdent(table) {
		return fmt.Errorf("invalid table identifier %q", table)
	}
	cols := make([]string, 0, len(row))
	for k := range row {
		if !isValidSQLIdent(k) {
			return fmt.Errorf("invalid column identifier %q on table %q", k, table)
		}
		cols = append(cols, k)
	}
	// Stable column order so generated SQL is deterministic in tests/logs.
	sortStrings(cols)

	args := make([]any, 0, len(cols))
	placeholders := make([]string, 0, len(cols))
	for i, c := range cols {
		args = append(args, row[c])
		placeholders = append(placeholders, placeholder(dialect, i+1))
	}

	q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		quoteIdent(dialect, table),
		joinQuoted(dialect, cols),
		strings.Join(placeholders, ", "),
	)
	_, err := db.ExecContext(ctx, q, args...)
	return err
}

// placeholder returns the dialect-specific positional placeholder.
func placeholder(dialect string, n int) string {
	if dialect == config.DriverPostgres {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

// quoteIdent quotes an identifier. Both supported dialects accept double
// quotes around identifiers — including sqlite for reserved words like
// "primary" on the attachments table. Any embedded double-quote is escaped
// per the SQL standard (and shared dialect behavior) by doubling it, so a
// stray quote can never close the identifier and inject SQL. Callers should
// still validate identifiers via isValidSQLIdent for attacker-supplied input;
// this escape is defence-in-depth, not the primary gate.
func quoteIdent(_ string, ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// isValidSQLIdent returns true if s is a syntactically conservative SQL
// identifier: a lower-case ASCII letter or underscore followed by lower-case
// letters, digits, or underscores. Upper case is refused because SQLite matches
// column names case-insensitively, so a case variant would name the same column
// while evading exact-name checks; every column in the schema is lower case. The import path runs JSON map keys through this before they
// are interpolated as column names, so a hostile export zip cannot smuggle
// SQL into a table name or column list. dumpTable populates these keys from
// rows.Columns(), which only ever returns plain identifiers, so every legit
// key satisfies this check.
func isValidSQLIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z',
			r == '_':
			// always allowed
		case (r >= '0' && r <= '9') && i > 0:
			// digits allowed anywhere except the first character
		default:
			return false
		}
	}
	return true
}

func joinQuoted(dialect string, cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = quoteIdent(dialect, c)
	}
	return strings.Join(out, ", ")
}

// enforceZipEntryLimit parses the central directory without constructing a
// zip.File per record. This runs before zip.NewReader so an archive containing
// hundreds of thousands of empty entries cannot exhaust memory during ZIP
// metadata parsing. The directory itself is bounded for the same reason.
func enforceZipEntryLimit(r io.ReaderAt, size int64, maxEntries int) error {
	directoryOffset, directorySize, declaredEntries, err := zipCentralDirectory(r, size)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	if declaredEntries > uint64(maxEntries) {
		return fmt.Errorf("import rejected: zip declares %d entries, exceeds limit %d", declaredEntries, maxEntries)
	}
	if directorySize > maxImportCentralDirectoryBytes {
		return fmt.Errorf("import rejected: zip central directory size %d exceeds limit %d", directorySize, maxImportCentralDirectoryBytes)
	}

	const centralHeaderSize = uint64(46)
	var consumed uint64
	count := 0
	header := make([]byte, centralHeaderSize)
	for consumed < directorySize {
		if directorySize-consumed < centralHeaderSize {
			return errors.New("import rejected: malformed zip central directory")
		}
		if _, err := r.ReadAt(header, directoryOffset+int64(consumed)); err != nil {
			return fmt.Errorf("open zip central directory: %w", err)
		}
		if binary.LittleEndian.Uint32(header[:4]) != 0x02014b50 {
			return errors.New("import rejected: malformed zip central directory entry")
		}
		nameLen := uint64(binary.LittleEndian.Uint16(header[28:30]))
		extraLen := uint64(binary.LittleEndian.Uint16(header[30:32]))
		commentLen := uint64(binary.LittleEndian.Uint16(header[32:34]))
		recordSize := centralHeaderSize + nameLen + extraLen + commentLen
		if recordSize > directorySize-consumed {
			return errors.New("import rejected: malformed zip central directory entry length")
		}
		consumed += recordSize
		count++
		if count > maxEntries {
			return fmt.Errorf("import rejected: zip entry count exceeds limit %d", maxEntries)
		}
	}
	return nil
}

// zipCentralDirectory returns the physical location of the central directory,
// including ZIP64 archives. Its size is read before archive/zip allocates any
// per-entry state; individual records are validated by enforceZipEntryLimit.
func zipCentralDirectory(r io.ReaderAt, size int64) (int64, uint64, uint64, error) {
	const (
		directoryEndLen   = 22
		directory64LocLen = 20
		directory64EndLen = 56
		maxDirectoryTail  = 65 * 1024
	)
	if size < directoryEndLen {
		return 0, 0, 0, zip.ErrFormat
	}

	tailLen := int64(maxDirectoryTail)
	if size < tailLen {
		tailLen = size
	}
	tail := make([]byte, tailLen)
	if _, err := r.ReadAt(tail, size-tailLen); err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, 0, err
	}

	endIndex := -1
	for i := len(tail) - directoryEndLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:i+4]) != 0x06054b50 {
			continue
		}
		commentLen := int(binary.LittleEndian.Uint16(tail[i+20 : i+22]))
		if i+directoryEndLen+commentLen <= len(tail) {
			endIndex = i
			break
		}
	}
	if endIndex < 0 {
		return 0, 0, 0, zip.ErrFormat
	}

	endOffset := size - tailLen + int64(endIndex)
	directorySize := uint64(binary.LittleEndian.Uint32(tail[endIndex+12 : endIndex+16]))
	records := uint64(binary.LittleEndian.Uint16(tail[endIndex+10 : endIndex+12]))
	directoryRelativeOffset := binary.LittleEndian.Uint32(tail[endIndex+16 : endIndex+20])
	if records == 0xffff || directorySize == 0xffffffff || directoryRelativeOffset == 0xffffffff {
		locatorOffset := endOffset - directory64LocLen
		if locatorOffset < 0 {
			return 0, 0, 0, zip.ErrFormat
		}
		locator := make([]byte, directory64LocLen)
		if _, err := r.ReadAt(locator, locatorOffset); err != nil {
			return 0, 0, 0, err
		}
		if binary.LittleEndian.Uint32(locator[:4]) != 0x07064b50 ||
			binary.LittleEndian.Uint32(locator[4:8]) != 0 ||
			binary.LittleEndian.Uint32(locator[16:20]) != 1 {
			return 0, 0, 0, zip.ErrFormat
		}
		zip64Offset := binary.LittleEndian.Uint64(locator[8:16])
		if size < directory64EndLen || zip64Offset > uint64(size-directory64EndLen) {
			return 0, 0, 0, zip.ErrFormat
		}
		end64 := make([]byte, directory64EndLen)
		if _, err := r.ReadAt(end64, int64(zip64Offset)); err != nil {
			return 0, 0, 0, err
		}
		if binary.LittleEndian.Uint32(end64[:4]) != 0x06064b50 {
			return 0, 0, 0, zip.ErrFormat
		}
		endOffset = int64(zip64Offset)
		records = binary.LittleEndian.Uint64(end64[32:40])
		directorySize = binary.LittleEndian.Uint64(end64[40:48])
	}
	if directorySize > uint64(endOffset) {
		return 0, 0, 0, zip.ErrFormat
	}
	return endOffset - int64(directorySize), directorySize, records, nil
}

// enforceZipUncompressedLimit rejects zip bombs before any member is opened.
// The ratio remains useful for small uploads, while the absolute archive and
// per-entry ceilings prevent a large configured request allowance from scaling
// the expansion budget without bound. Actual output is independently counted
// by importReadBudget as each accepted member is consumed.
func enforceZipUncompressedLimit(zr *zip.Reader, uploadSize int64) error {
	maxUncompressed := importUncompressedLimit(uploadSize)
	var total uint64
	for _, f := range zr.File {
		if f.UncompressedSize64 > maxImportEntryBytes {
			return fmt.Errorf("import rejected: zip entry %q declares uncompressed size %d, exceeds per-entry limit %d", f.Name, f.UncompressedSize64, maxImportEntryBytes)
		}
		if f.UncompressedSize64 > maxUncompressed-total {
			return fmt.Errorf("import rejected: zip cumulative uncompressed size exceeds limit %d", maxUncompressed)
		}
		total += f.UncompressedSize64
	}
	return nil
}

func importUncompressedLimit(uploadSize int64) uint64 {
	if uploadSize <= 0 {
		return 0
	}
	uploadBytes := uint64(uploadSize)
	if uploadBytes > maxImportUncompressedBytes/maxZipExpansionRatio {
		return maxImportUncompressedBytes
	}
	ratioLimit := uploadBytes * maxZipExpansionRatio
	if ratioLimit < maxImportUncompressedBytes {
		return ratioLimit
	}
	return maxImportUncompressedBytes
}

// importReadBudget counts bytes produced by the decompressor rather than
// trusting attacker-controlled central-directory sizes. Each opened member
// gets an additional type-specific ceiling (manifest, table, or attachment).
type importReadBudget struct {
	remaining uint64
}

func newImportReadBudget(limit uint64) *importReadBudget {
	return &importReadBudget{remaining: limit}
}

func (b *importReadBudget) open(f *zip.File, entryLimit uint64) (io.ReadCloser, error) {
	if f.UncompressedSize64 > entryLimit {
		return nil, fmt.Errorf("import rejected: zip entry %q declares uncompressed size %d, exceeds content limit %d", f.Name, f.UncompressedSize64, entryLimit)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	return &budgetedZipReader{
		ReadCloser:     r,
		name:           f.Name,
		entryRemaining: entryLimit,
		budget:         b,
	}, nil
}

type budgetedZipReader struct {
	io.ReadCloser
	name           string
	entryRemaining uint64
	budget         *importReadBudget
}

func (r *budgetedZipReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	allowed := uint64(len(p))
	if allowed > r.entryRemaining {
		allowed = r.entryRemaining
	}
	if allowed > r.budget.remaining {
		allowed = r.budget.remaining
	}
	if allowed == 0 {
		var probe [1]byte
		n, err := r.ReadCloser.Read(probe[:])
		if n == 0 {
			return 0, err
		}
		if r.entryRemaining == 0 {
			return 0, fmt.Errorf("import rejected: decompressed zip entry %q exceeds content limit", r.name)
		}
		return 0, errors.New("import rejected: actual cumulative uncompressed size exceeds limit")
	}

	n, err := r.ReadCloser.Read(p[:int(allowed)])
	r.entryRemaining -= uint64(n)
	r.budget.remaining -= uint64(n)
	return n, err
}

// specFKCols returns the foreign key columns that the import spec remaps.
// Rejecting other foreign key columns prevents references to another group's rows.
func specFKCols(spec tableSpec) map[string]struct{} {
	out := make(map[string]struct{})
	if spec.currencyFK != "" {
		out[spec.currencyFK] = struct{}{}
	}
	for _, c := range spec.groupCols {
		out[c] = struct{}{}
	}
	for _, c := range spec.userCols {
		out[c] = struct{}{}
	}
	for c := range spec.fkCols {
		out[c] = struct{}{}
	}
	for c := range spec.deferCols {
		out[c] = struct{}{}
	}
	for _, c := range spec.omitColumns {
		out[c] = struct{}{}
	}
	return out
}

type archiveRowIDs map[string]map[string]string

func (ids archiveRowIDs) remember(table, oldID, newID string) error {
	if ids[table] == nil {
		ids[table] = make(map[string]string)
	}
	if _, exists := ids[table][oldID]; exists {
		return fmt.Errorf("duplicate %s archive ID %q", table, oldID)
	}
	ids[table][oldID] = newID
	return nil
}

// remapForeignKey substitutes an old FK value with its remapped new value. A
// value that is not in the id map is a hard error: every row an export
// can legitimately reference lives in the same zip, so an unknown id can
// only come from a hand-crafted archive. Passing the original value
// through would let it satisfy the DB FK constraint against a row owned
// by a different group (the FKs are id-only, with no group component),
// which is a cross-tenant write.
func (idMap archiveRowIDs) remapForeignKey(target string, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	if fmt.Sprint(v) == "" {
		return nil, nil
	}
	s, err := normalizeImportUUID(v)
	if err != nil {
		return nil, fmt.Errorf("foreign key is not a UUID: %w", err)
	}
	if mapping, ok := idMap[target]; ok {
		if newID, found := mapping[s]; found {
			return newID, nil
		}
	}
	return nil, fmt.Errorf("foreign key %q references a %s row that is not part of this export", s, target)
}

// replayImportRows reads each table file from the zip, regenerates every PK,
// remaps group/user/FK columns and inserts the row into tx. Attachment paths
// were already prepared when their bytes were staged. Self-referential
// and forward-circular FKs are stashed and patched in a second pass so the
// first INSERT can succeed before the referenced row exists.
func (s *ExportService) replayImportRows(ctx context.Context, tx *sql.Tx, spool string, gid, userID uuid.UUID, currency string, manifest Manifest, attachmentRows []map[string]any) error {
	version := manifest.SchemaVersion
	legacyCostCutoff := maintenanceArchiveCutoff(manifest.ExportedAt)
	idMap := make(archiveRowIDs)
	deletedStockSources := make(map[string]string)

	remapFK := idMap.remapForeignKey

	type deferredUpdate struct {
		table, col, newID, oldFKValue, targetTable string
	}
	var deferred []deferredUpdate

	for _, spec := range exportTables {
		if !spec.includesArchiveTable(manifest) {
			continue
		}
		var dbCols, boolCols, dbFKCols, knownFKCols map[string]struct{}
		var scalarTypes map[string]string
		initialized := false
		err := forEachRestoreRow(spool, spec.name, attachmentRows, func(row map[string]any) error {
			if err := prepareArchiveRow(spec, version, legacyCostCutoff, row); err != nil {
				return err
			}
			if spec.currencyFK != "" && row[spec.currencyFK] != nil && row[spec.currencyFK] != currency {
				return fmt.Errorf("invalid service price currency in %s", spec.name)
			}
			// Introspect lazily and once per non-empty table. The shape is fixed
			// for the whole file even though rows are now decoded one at a time.
			if !initialized {
				var err error
				dbCols, err = tableColumns(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				boolCols, err = boolColumns(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				dbFKCols, err = fkColumns(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				knownFKCols = specFKCols(spec)
				scalarTypes, err = archiveScalarTypes(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				initialized = true
			}
			if err := rejectUnknownColumns(row, spec.name, dbCols); err != nil {
				return err
			}
			if err := rejectUnmappedFKColumns(row, spec.name, dbFKCols, knownFKCols); err != nil {
				return err
			}
			if err := coerceBoolColumns(row, boolCols); err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			if err := bindArchiveScalars(row, scalarTypes); err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			if err := remapArchiveTemplateDefaults(spec.name, row, remapFK); err != nil {
				return err
			}
			if err := remapPartsArchiveRow(spec.name, row, idMap, deletedStockSources); err != nil {
				return err
			}
			remapItemHistoryRef(spec.name, row, idMap)
			newID, err := remapImportRow(row, spec, gid, userID, remapFK, idMap.remember)
			if err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			searchfold.Restore(spec.name, row)
			for col, target := range spec.deferCols {
				if v, ok := row[col]; ok && v != nil && v != "" {
					if newID != "" {
						oldFKValue, err := normalizeImportUUID(v)
						if err != nil {
							return fmt.Errorf("insert %s: column %q is not a UUID: %w", spec.name, col, err)
						}
						deferred = append(deferred, deferredUpdate{
							table:       spec.name,
							col:         col,
							newID:       newID,
							oldFKValue:  oldFKValue,
							targetTable: target,
						})
					}
					row[col] = nil
				}
			}
			if err := insertImportRow(ctx, tx, s.dialect, spec, gid, row); err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("read %s.json: %w", spec.name, err)
		}
	}

	// Apply deferred updates (self-referential and forward-circular FKs).
	for _, d := range deferred {
		newFK, err := remapFK(d.targetTable, d.oldFKValue)
		if err != nil {
			return fmt.Errorf("deferred update %s.%s: %w", d.table, d.col, err)
		}
		q := fmt.Sprintf("UPDATE %s SET %s = %s WHERE id = %s",
			d.table, d.col, placeholder(s.dialect, 1), placeholder(s.dialect, 2))
		if _, err := tx.ExecContext(ctx, q, newFK, d.newID); err != nil {
			return fmt.Errorf("deferred update %s.%s: %w", d.table, d.col, err)
		}
	}

	return nil
}

func remapArchiveTemplateDefaults(table string, row map[string]any, remapFK func(string, any) (any, error)) error {
	if table != "entity_templates" {
		return nil
	}
	return remapTemplateTagDefaults(row, remapFK)
}

func maintenanceArchiveCutoff(exportedAt time.Time) string {
	if exportedAt.IsZero() {
		return ""
	}
	return min(exportedAt.UTC().Format(time.DateOnly), time.Now().UTC().Format(time.DateOnly))
}

func restoreLegacyMaintenanceCost(row map[string]any, cutoff string) {
	delete(row, "estimated_cost")
	delete(row, "actual_cost")
	row["legacy_cost_status"] = "unclassified"
	raw, ok := row["date"].(string)
	cost, costErr := strconv.ParseFloat(fmt.Sprint(row["cost"]), 64)
	if !ok || costErr != nil || cost == 0 || cutoff == "" {
		return
	}
	at, err := parseArchiveTime(raw)
	if err == nil && at.Year() >= 100 && at.UTC().Format(time.DateOnly) <= cutoff {
		row["legacy_cost_status"] = "historical"
	}
}

func prepareArchiveRow(spec tableSpec, version int, legacyCostCutoff string, row map[string]any) error {
	if strings.HasPrefix(spec.name, "cable_") {
		for _, col := range []string{"created_at", "updated_at", "occurred_at", "observed_at", "connected_at", "disconnected_at"} {
			if raw, ok := row[col].(string); ok {
				at, err := time.Parse(time.RFC3339Nano, raw)
				if err != nil {
					return fmt.Errorf("invalid cable timestamp in %s: %w", col, err)
				}
				row[col] = at.UTC()
			}
		}
	}
	if version >= 2 && spec.omitFromExport {
		return fmt.Errorf("archive contains local-only %s rows", spec.name)
	}
	for _, col := range spec.omitColumns {
		delete(row, col)
	}
	switch spec.name {
	case partsActions:
		return validateWheelArchiveAction(version, row)
	case "label_templates":
		// Archive v21 includes shared designs only. Validate the raw
		// archive value using the same conversion as the SQL binder.
		shared, err := valueToBool(row["is_shared"])
		if err != nil || !shared {
			return errors.New("archive contains a non-shared label template")
		}
	case "garage_corrections":
		row["historical"] = true
	case itemHistoryTable:
		// Runs are not in archives, and a restored row is marked so nothing
		// treats it as written by this instance.
		row["imported"] = true
	case maintenanceArchiveTable:
		if err := normalizeArchiveDates(row, version, "date", "scheduled_date"); err != nil {
			return err
		}
		if version < maintenanceCostArchiveVersion {
			restoreLegacyMaintenanceCost(row, legacyCostCutoff)
		}
	case "entity_fields":
		normalizeLegacyCustomFieldTime(row, version)
	case entitiesTable:
		if err := normalizeArchiveDates(row, version, "purchase_date", "sold_date", "warranty_expires", "estimated_market_value_date"); err != nil {
			return err
		}
		return checkArchiveDispositionRow(row)
	case garageenergyevent.Table:
		column := garageenergyevent.FieldOccurredAt
		raw, _ := row[column].(string)
		at, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return fmt.Errorf("invalid energy timestamp in %s: %w", column, err)
		}
		if at.Nanosecond() != 0 {
			return fmt.Errorf("%w: energy timestamps must use whole seconds", garage.ErrEnergyInput)
		}
		// Use the driver's timestamp representation so SQLite comparisons match live writes.
		row[column] = at.UTC()
	}
	return nil
}

// remapImportRow rewrites a single row in place: regenerates its PK, swaps
// group/user/FK columns. Returns the new PK (empty
// for junction tables with no pkCol) so the caller can record deferred FK
// updates against it.
func remapImportRow(
	row map[string]any,
	spec tableSpec,
	gid, userID uuid.UUID,
	remapFK func(target string, v any) (any, error),
	rememberID func(table, oldID, newID string) error,
) (string, error) {
	var newID string
	if spec.pkCol != "" {
		if v, ok := row[spec.pkCol]; ok && v != nil {
			old, err := normalizeImportUUID(v)
			if err != nil {
				return "", fmt.Errorf("column %q is not a UUID: %w", spec.pkCol, err)
			}
			newID = uuid.NewString()
			row[spec.pkCol] = newID
			if err := rememberID(spec.name, old, newID); err != nil {
				return "", err
			}
		}
	}
	for _, col := range spec.groupCols {
		if _, ok := row[col]; ok {
			row[col] = gid.String()
		}
	}
	for _, col := range spec.userCols {
		if _, ok := row[col]; ok {
			row[col] = userID.String()
		}
	}
	for col, target := range spec.fkCols {
		if v, ok := row[col]; ok {
			newV, err := remapFK(target, v)
			if err != nil {
				return "", fmt.Errorf("column %q: %w", col, err)
			}
			row[col] = newV
		}
	}
	return newID, nil
}

func normalizeImportUUID(v any) (string, error) {
	id, err := uuid.Parse(fmt.Sprint(v))
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func remapArchiveAttachment(row map[string]any, source, destination uuid.UUID, newID string) error {
	if newID == "" {
		return errors.New("attachment missing ID")
	}
	raw, ok := row["path"].(string)
	if !ok || raw == "" {
		return errors.New("attachment row has empty/non-string path")
	}
	mimeType, _ := row["mime_type"].(string)
	isExternal := repo.IsExternalAttachment(mimeType)
	hasThumbnail := row["attachment_thumbnail"] != nil && row["attachment_thumbnail"] != ""
	if row["type"] == "thumbnail" {
		if isExternal || row["entity_attachments"] != nil {
			return errors.New("thumbnail must be a local file belonging only to its original attachment")
		}
	} else if isExternal && hasThumbnail {
		return errors.New("external attachment cannot have a thumbnail")
	}
	if isExternal {
		u, ok := repo.ParseExternalAttachmentURL(raw)
		if !ok {
			return errors.New("external attachment must be a valid absolute HTTP(S) URL")
		}
		row["path"] = u.String()
		row["mime_type"] = repo.MimeTypeLinkURL
		return nil
	}
	if _, err := repo.LocalAttachmentPath(source, raw, mimeType); err != nil {
		return fmt.Errorf("attachment path does not live under source group's documents prefix: %w", err)
	}
	// Restore every file to a fresh immutable key in the destination.
	row["path"] = destination.String() + "/documents/restore-" + newID
	return nil
}

// wipeGroup deletes every group-scoped row in the export table list, in
// reverse dependency order. Used before an import so the seeded
// defaults don't pollute the restored collection.
//
// Reusing exportTables means new tables are wiped automatically once they're
// added to the export schema — no separate list to keep in sync.
func wipeGroup(ctx context.Context, db sqlExecer, dialect string, gid uuid.UUID) error {
	if _, err := db.ExecContext(ctx, rebindPlaceholders("DELETE FROM item_edit_receipts WHERE group_id = ?", dialect), gid.String()); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, rebindPlaceholders("DELETE FROM attachment_upload_receipts WHERE group_id = ?", dialect), gid.String()); err != nil {
		return err
	}
	for i := len(exportTables) - 1; i >= 0; i-- {
		spec := exportTables[i]
		if spec.scope == "" || spec.keepOnWipe {
			continue
		}
		q := "DELETE FROM " + quoteIdent(dialect, spec.name) +
			" WHERE " + rebindPlaceholders(spec.scope, dialect)
		args := make([]any, 0, strings.Count(spec.scope, "?"))
		for j := 0; j < cap(args); j++ {
			args = append(args, gid.String())
		}
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("wipe %s: %w", spec.name, err)
		}
	}
	return nil
}

// sortStrings is a tiny inlined sort to keep the file dependency-light.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func (s *ExportService) validateRestoredInventory(ctx context.Context, tx *sql.Tx, gid uuid.UUID, mf Manifest) error {
	if err := checkRestoredReferences(ctx, tx, s.dialect); err != nil {
		return err
	}
	if err := checkRestoredVehicleItems(ctx, tx, s.dialect, gid); err != nil {
		return err
	}
	if mf.SchemaVersion >= cableArchiveVersion {
		if mf.SchemaVersion <= 19 {
			if err := repairLegacyCableCorrections(ctx, tx, s.dialect, gid); err != nil {
				return err
			}
		}
		if err := validateRestoredCables(ctx, tx, s.dialect, gid); err != nil {
			return err
		}
	}
	if err := s.finishGarageRestore(ctx, tx, gid, mf.SchemaVersion); err != nil {
		return err
	}
	if mf.SchemaVersion >= partsArchiveVersion {
		if err := repo.ValidateRestoredParts(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore part and stock history: %w", err)
		}
	}
	if mf.SchemaVersion >= ownershipArchiveVersion {
		if err := repo.ValidateRestoredOwnership(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore Garage ownership: %w", err)
		}
	}

	if mf.SchemaVersion >= issueArchiveVersion {
		if err := repo.ValidateRestoredIssues(ctx, tx, s.dialect, gid); err != nil {
			return fmt.Errorf("restore Garage issues and projects: %w", err)
		}
	}

	return nil
}
