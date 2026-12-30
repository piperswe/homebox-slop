package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const csvLocationKind = "location"

func entityServiceTracer() trace.Tracer {
	return otel.Tracer("service")
}

func recordServiceSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

var (
	ErrNotFound     = errors.New("not found")
	ErrFileNotFound = errors.New("file not found")
)

type EntityService struct {
	currencies *currencies.CurrencyRegistry
	repo       *repo.AllRepos

	filepath string

	autoIncrementAssetID bool
}

func (svc *EntityService) Create(ctx Context, entity repo.EntityCreate) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.Create",
		trace.WithAttributes(
			attribute.String("group.id", ctx.GID.String()),
			attribute.String("entity.name", entity.Name),
			attribute.Bool("svc.auto_increment_asset_id", svc.autoIncrementAssetID),
		))
	defer span.End()
	ctx.Context = spanCtx

	out, _, err := svc.repo.Entities.CreateWithOptions(ctx, ctx.GID, entity, repo.EntityCreateOptions{AutoAssetID: svc.autoIncrementAssetID})
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.String("entity.id", out.ID.String()))
	return out, nil
}

func (svc *EntityService) CreateImportedItem(ctx Context, entity repo.EntityCreate, extend func(repo.EntityOut, *repo.EntityUpdate) error) (repo.EntityOut, bool, error) {
	return svc.repo.Entities.CreateWithOptions(ctx, ctx.GID, entity, repo.EntityCreateOptions{
		AutoAssetID:     svc.autoIncrementAssetID,
		ReplayImportRef: true,
		Extend:          extend,
	})
}

// CreateContainer creates a location, giving it an asset ID the way Create does.
func (svc *EntityService) CreateContainer(ctx Context, entity repo.EntityCreate) (repo.EntityOut, error) {
	return svc.repo.Entities.CreateContainerWithAssetID(ctx, ctx.GID, entity, svc.autoIncrementAssetID)
}

func (svc *EntityService) CreateFromTemplate(ctx Context, data repo.EntityCreateFromTemplate) (repo.EntityOut, error) {
	data.DisableAutoAssetID = !svc.autoIncrementAssetID
	return svc.repo.Entities.CreateFromTemplate(ctx, ctx.GID, data)
}

func (svc *EntityService) SplitByGroup(ctx context.Context, gid uuid.UUID, source repo.EntityUpdate, expected time.Time, options repo.DuplicateOptions, configure func(repo.EntityOut, *repo.EntityUpdate) error) (repo.EntityOut, repo.EntityOut, error) {
	options.DisableAutoAssetID = !svc.autoIncrementAssetID
	return svc.repo.Entities.SplitByGroup(ctx, gid, source, expected, options, configure)
}

func (svc *EntityService) Duplicate(ctx Context, gid, id uuid.UUID, options repo.DuplicateOptions) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.Duplicate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.source_id", id.String()),
			attribute.Bool("options.copy_maintenance", options.CopyMaintenance),
			attribute.Bool("options.copy_attachments", options.CopyAttachments),
			attribute.Bool("options.copy_custom_fields", options.CopyCustomFields),
		))
	defer span.End()
	ctx.Context = spanCtx

	options.DisableAutoAssetID = !svc.autoIncrementAssetID
	out, err := svc.repo.Entities.Duplicate(ctx, gid, id, options)
	if err != nil {
		recordServiceSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.String("entity.id", out.ID.String()))
	return out, nil
}

func (svc *EntityService) EnsureAssetID(ctx context.Context, gid uuid.UUID) (int, error) {
	return svc.repo.Entities.EnsureAssetIDs(ctx, gid)
}

// EnsureAssetIDsAtStartup allocates asset IDs in every collection that has
// items without one, covering locations migrated from the old schema, and
// returns how many it allocated per collection.
//
// A collection that still holds only its starter rows is left alone: giving
// its locations asset IDs would stop an archive from being restored into it.
// Everywhere else each allocation is recorded in the item's history as the
// system's change, so it runs with no actor in ctx.
func (svc *EntityService) EnsureAssetIDsAtStartup(ctx context.Context) (map[uuid.UUID]int, error) {
	groups, err := svc.repo.Groups.GetAllGroups(ctx, uuid.Nil)
	if err != nil {
		return nil, err
	}
	ctx = repo.WithActor(ctx, repo.Actor{Kind: repo.ActorSystem})
	assigned := make(map[uuid.UUID]int)
	var failed error
	for _, g := range groups {
		pristine, err := svc.repo.Groups.IsPristineSeed(ctx, g.ID)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("collection %s: %w", g.ID, err))
			continue
		}
		if pristine {
			continue
		}
		n, err := svc.repo.Entities.EnsureAssetIDs(ctx, g.ID)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("collection %s: %w", g.ID, err))
			continue
		}
		if n > 0 {
			assigned[g.ID] = n
		}
	}
	return assigned, failed
}

func (svc *EntityService) EnsureImportRef(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.EnsureImportRef",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	count, err := svc.repo.Entities.EnsureImportRefs(ctx, gid)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	span.SetAttributes(attribute.Int("entities.patched.count", count))
	return count, err
}

func serializeLocation[T ~[]string](location T) string {
	return strings.Join(location, "/")
}

// CsvImport imports entities from a CSV file using the standard defined format.
//
// CsvImport applies the following rules/operations
//
//  1. If the entity does not exist, it is created.
//  2. If the entity has an ImportRef and it exists it is skipped
//  3. Locations and Tags are created if they do not exist.
func (svc *EntityService) CsvImport(ctx context.Context, gid uuid.UUID, data io.Reader) (int, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	_, readSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.readCsv")
	sheet := reporting.IOSheet{}

	err := sheet.Read(data)
	if err != nil {
		recordServiceSpanError(readSpan, err)
		readSpan.End()
		recordServiceSpanError(span, err)
		return 0, err
	}
	readSpan.SetAttributes(attribute.Int("rows.count", len(sheet.Rows)))
	readSpan.End()
	span.SetAttributes(attribute.Int("rows.count", len(sheet.Rows)))

	return svc.repo.RunInventoryCSVTransaction(ctx, gid, func(work *repo.InventoryCSVTransaction) (int, error) {
		return svc.csvImportRows(ctx, gid, &sheet, work)
	})
}

//nolint:gocyclo // The import orchestrator keeps all row writes, validation and rollback in one transaction.
func (svc *EntityService) csvImportRows(ctx context.Context, gid uuid.UUID, sheet *reporting.IOSheet, work *repo.InventoryCSVTransaction) (int, error) {
	span := trace.SpanFromContext(ctx)
	saved := map[uuid.UUID]uuid.UUID{}
	if err := bindCSVExportRefs(ctx, gid, sheet.Rows, work); err != nil {
		return 0, err
	}
	if err := svc.preflightCableCSV(ctx, gid, sheet, work); err != nil {
		return 0, err
	}
	if err := svc.preflightGarageCSV(ctx, gid, sheet, saved, work); err != nil {
		return 0, err
	}
	var err error

	// ========================================
	// Tags

	var tagMap map[string]uuid.UUID
	{
		tagsCtx, tagsSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.loadTags")
		tags, err := work.TagSummaries(tagsCtx, gid)
		if err != nil {
			recordServiceSpanError(tagsSpan, err)
			tagsSpan.End()
			recordServiceSpanError(span, err)
			return 0, err
		}

		tagMap = lo.SliceToMap(tags, func(tag repo.TagSummary) (string, uuid.UUID) {
			return tag.Name, tag.ID
		})
		tagsSpan.SetAttributes(attribute.Int("tags.count", len(tags)))
		tagsSpan.End()
	}

	// ========================================
	// Locations

	locationMap := newCSVLocationIndex()
	{
		locsCtx, locsSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.loadLocations")
		locations, err := work.LocationTree(locsCtx, gid)
		if err != nil {
			recordServiceSpanError(locsSpan, err)
			locsSpan.End()
			recordServiceSpanError(span, err)
			return 0, err
		}
		var traverse func(*repo.TreeItem, uuid.UUID)
		traverse = func(location *repo.TreeItem, parentID uuid.UUID) {
			locationMap.put(location.ID, parentID, location.Name)
			for _, child := range location.Children {
				traverse(child, location.ID)
			}
		}
		for _, location := range locations {
			traverse(&location, uuid.Nil)
		}
		locsSpan.SetAttributes(attribute.Int("locations.tree.count", len(locations)))
		locsSpan.SetAttributes(attribute.Int("locations.flat.count", len(locationMap.byID)))
		locsSpan.End()
	}

	// ========================================
	// Import entities

	// Asset ID Pre-Check
	highestAID := repo.AssetID(-1)
	if svc.autoIncrementAssetID {
		highestAID, err = work.GetHighestAssetID(ctx, gid)
		if err != nil {
			recordServiceSpanError(span, err)
			return 0, err
		}
		// Reserve explicit asset values before allocating, regardless of their
		// position in the input sheet. The writer lock also serializes creates.
		for _, row := range sheet.Rows {
			highestAID = max(highestAID, row.AssetID)
		}
	}

	importCtx, importSpan := entityServiceTracer().Start(ctx, "service.EntityService.CsvImport.importRows",
		trace.WithAttributes(attribute.Int("rows.count", len(sheet.Rows))))
	defer importSpan.End()

	finished := 0
	rowLocationIDs := make(map[string]uuid.UUID, len(sheet.Rows))

	// Restore explicit location rows before items and parents before descendants.
	order, err := csvImportOrder(sheet.Rows)
	if err != nil {
		return 0, err
	}
	claimedLocationRows := map[uuid.UUID]bool{}

	for _, i := range order {
		row := sheet.Rows[i]

		rowCtx, rowSpan := entityServiceTracer().Start(importCtx, "service.EntityService.CsvImport.row",
			trace.WithAttributes(
				attribute.Int("row.index", i),
				attribute.String("row.name", row.Name),
				attribute.String("row.import_ref", row.ImportRef),
				attribute.Int("row.tags.count", len(row.TagStr)),
				attribute.Int("row.location.depth", len(row.Location)),
			))
		ctx := rowCtx

		createRequired := true
		var matchedLocation uuid.UUID

		if row.ImportRef != "" {
			exists, err := work.CheckRef(ctx, gid, row.ImportRef)
			if err != nil {
				wrapped := fmt.Errorf("error checking for existing entity with ref %q: %w", row.ImportRef, err)
				recordServiceSpanError(rowSpan, wrapped)
				rowSpan.End()
				recordServiceSpanError(importSpan, wrapped)
				recordServiceSpanError(span, wrapped)
				return 0, wrapped
			}

			if exists {
				createRequired = false
			}
		}

		// ========================================
		// Pre-Create tags as necessary
		tagIds := make([]uuid.UUID, len(row.TagStr))

		if len(row.TagStr) > 0 {
			tagsCtx, tagsSpan := entityServiceTracer().Start(rowCtx, "service.EntityService.CsvImport.row.tags",
				trace.WithAttributes(attribute.Int("tags.count", len(row.TagStr))))
			tagsCreated := 0
			for j := range row.TagStr {
				tag := row.TagStr[j]

				id, ok := tagMap[tag]
				if !ok {
					newTag, err := work.Tags.Create(tagsCtx, gid, repo.TagCreate{Name: tag})
					if err != nil {
						recordServiceSpanError(tagsSpan, err)
						tagsSpan.End()
						recordServiceSpanError(rowSpan, err)
						rowSpan.End()
						recordServiceSpanError(importSpan, err)
						recordServiceSpanError(span, err)
						return 0, err
					}
					id = newTag.ID
					tagsCreated++
				}

				tagIds[j] = id
				tagMap[tag] = id
			}
			tagsSpan.SetAttributes(attribute.Int("tags.created.count", tagsCreated))
			tagsSpan.End()
		}

		// ========================================
		// Pre-Create Locations as necessary
		var locationID uuid.UUID
		if createRequired || csvHasLocation(sheet) {
			locationID, err = svc.csvImportRowLocation(rowCtx, gid, row, locationMap, work)
		}
		if err != nil {
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		if createRequired && row.EntityKind == csvLocationKind {
			matchedLocation, err = matchCSVLocationRow(ctx, gid, row, locationID, locationMap, work)
			if err != nil {
				rowSpan.End()
				return 0, err
			}
			createRequired = matchedLocation == uuid.Nil
		}
		rowSpan.SetAttributes(attribute.Bool("row.create_required", createRequired))

		if row.ImportRef != "" && csvHasLocation(sheet) {
			rowLocationIDs[row.ImportRef] = locationID
		}

		// Auto-incrementing an asset ID is only appropriate when a brand new
		// entity is being created. Re-importing a row whose import ref already
		// exists must not consume a new asset ID, otherwise repeated imports of
		// the same file keep bumping the item's asset ID (#1100).
		var effAID repo.AssetID
		if svc.autoIncrementAssetID && row.AssetID.Nil() && createRequired {
			if highestAID == repo.AssetID(math.MaxInt64) {
				rowSpan.End()
				return 0, fmt.Errorf("%w: CSV row %d: no asset IDs remain", reporting.ErrInvalidCSV, i+2)
			}
			effAID = highestAID + 1
			highestAID++
		} else {
			effAID = row.AssetID
		}

		// ========================================
		// Create Entity
		var entity repo.EntityOut
		switch {
		case createRequired:
			quantity := row.Quantity
			if !sheet.HasQuantity(i) {
				quantity = 1
			}
			newEntity := repo.EntityCreate{
				ImportRef:   row.ImportRef,
				Name:        row.Name,
				Quantity:    quantity,
				Description: row.Description,
				AssetID:     effAID,
				ParentID:    locationID,
				TagIDs:      tagIds,
			}

			if row.EntityKind == csvLocationKind {
				entity, err = work.CreateContainer(ctx, gid, newEntity)
			} else {
				entity, err = work.Create(ctx, gid, newEntity)
			}
			if err != nil {
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		case matchedLocation != uuid.Nil:
			entity, err = work.GetOneByGroup(ctx, gid, matchedLocation)
			if err == nil && row.ImportRef != "" && entity.ImportRef != row.ImportRef {
				if entity.ImportRef != "" {
					err = fmt.Errorf("location %q already has a different import reference", row.Name)
				} else {
					err = work.Patch(ctx, gid, entity.ID, repo.EntityPatch{ImportRef: &row.ImportRef})
				}
			}
			if err != nil {
				rowSpan.End()
				return 0, err
			}
		default:
			entity, err = work.GetByRef(ctx, gid, row.ImportRef)
			if err != nil {
				recordServiceSpanError(rowSpan, err)
				rowSpan.End()
				recordServiceSpanError(importSpan, err)
				recordServiceSpanError(span, err)
				return 0, err
			}
		}

		isLocation := entity.EntityType != nil && entity.EntityType.IsLocation
		if row.EntityKind != "" && isLocation != (row.EntityKind == csvLocationKind) {
			rowSpan.End()
			return 0, fmt.Errorf("CSV row %d: the import reference belongs to a record of another kind (item or location)", i+2)
		}
		if entity.ID == uuid.Nil {
			wrapped := fmt.Errorf("entity ID is nil for entity with import ref %q", row.ImportRef)
			recordServiceSpanError(rowSpan, wrapped)
			rowSpan.End()
			recordServiceSpanError(importSpan, wrapped)
			recordServiceSpanError(span, wrapped)
			return 0, wrapped
		}
		rowSpan.SetAttributes(attribute.String("entity.id", entity.ID.String()))

		err = svc.applyCSVRow(ctx, gid, sheet, i, entity, tagIds, locationID, work)
		if err != nil {
			recordServiceSpanError(rowSpan, err)
			rowSpan.End()
			recordServiceSpanError(importSpan, err)
			recordServiceSpanError(span, err)
			return 0, err
		}

		if isLocation {
			if claimedLocationRows[entity.ID] {
				rowSpan.End()
				return 0, fmt.Errorf("CSV row %d: duplicate location row for %q", i+2, row.Name)
			}
			claimedLocationRows[entity.ID] = true
			updated, err := work.GetOneByGroup(ctx, gid, entity.ID)
			if err != nil {
				rowSpan.End()
				return 0, err
			}
			var parentID uuid.UUID
			if updated.Parent != nil {
				parentID = updated.Parent.ID
			}
			locationMap.put(updated.ID, parentID, updated.Name)
		}
		finished++
		rowSpan.End()
	}

	if err := svc.finishCSVLocations(ctx, gid, sheet.Rows, saved, rowLocationIDs, work); err != nil {
		recordServiceSpanError(importSpan, err)
		recordServiceSpanError(span, err)
		return 0, err
	}
	importSpan.SetAttributes(attribute.Int("rows.imported.count", finished))
	span.SetAttributes(attribute.Int("rows.imported.count", finished))
	return finished, nil
}

// Check every matched row before creating any of the import's tags,
// locations or items. Sale and archive edits can then use ordinary item writes.
func (svc *EntityService) preflightGarageCSV(ctx context.Context, gid uuid.UUID, sheet *reporting.IOSheet, saved map[uuid.UUID]uuid.UUID, work *repo.InventoryCSVTransaction) error {
	for i, row := range sheet.Rows {
		if sheet.Has("HB.name") && strings.TrimSpace(row.Name) == "" {
			return fmt.Errorf("CSV row %d: empty name", i+2)
		}
		if row.ImportRef == "" {
			continue
		}
		item, err := work.GetByRef(ctx, gid, row.ImportRef)
		if ent.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		saved[item.ID] = uuid.Nil
		if item.LocationID != nil {
			saved[item.ID] = *item.LocationID
		}
		effective, err := sheet.Overlay(i, item)
		if err != nil {
			return fmt.Errorf("CSV row %d: %w", i+2, err)
		}
		if effective.Quantity != 1 {
			if err := work.CheckCableIdentity(ctx, gid, item.ID); err != nil {
				return fmt.Errorf("CSV row %d: %w", i+2, err)
			}
		}
		hasHistory, err := work.HasGarageHistory(ctx, gid, item.ID)
		if err != nil {
			return err
		}
		if !hasHistory {
			continue
		}
		if effective.Quantity != 1 {
			return fmt.Errorf("CSV row %d: %w", i+2, repo.ErrGarageIdentity)
		}
		if effective.Manufacturer != item.Manufacturer || effective.ModelNumber != item.ModelNumber ||
			effective.SerialNumber != item.SerialNumber || (!effective.AssetID.Nil() && effective.AssetID != item.AssetID) ||
			effective.Archived != item.Archived || !effective.SoldDate.Time().Equal(item.SoldDate.Time()) ||
			effective.SoldTo != item.SoldTo || effective.SoldPrice != item.SoldPrice || effective.SoldNotes != item.SoldNotes {
			return fmt.Errorf("CSV row %d: %w", i+2, repo.ErrGarageReview)
		}
	}
	return nil
}

// csvImportRowLocation resolves an exact reference when the CSV carries one.
// The legacy human-readable path may only identify an unambiguous child at
// each level. Distinct same-name locations are never silently collapsed.
func (svc *EntityService) csvImportRowLocation(ctx context.Context, gid uuid.UUID, row reporting.ExportCSVRow, locationMap *csvLocationIndex, work *repo.InventoryCSVTransaction) (uuid.UUID, error) {
	if row.LocationImportRef != "" {
		location, err := work.GetByRef(ctx, gid, row.LocationImportRef)
		if err == nil {
			if location.EntityType == nil || !location.EntityType.IsLocation {
				return uuid.Nil, fmt.Errorf("CSV location reference %q is not a location", row.LocationImportRef)
			}
			return location.ID, nil
		}
		if !ent.IsNotFound(err) || len(row.Location) == 0 {
			return uuid.Nil, fmt.Errorf("resolve CSV location reference %q: %w", row.LocationImportRef, err)
		}
		// Filtered exports may omit the location row. Its complete path
		// can still create/adopt the referenced leaf, but only via
		// unambiguous ancestor segments and without stealing another ref.
	}
	var parentID uuid.UUID
	for i, name := range row.Location {
		if i == len(row.Location)-1 && row.LocationImportRef != "" {
			leaf := reporting.ExportCSVRow{Name: name, ImportRef: row.LocationImportRef}
			id, err := matchCSVLocationRow(ctx, gid, leaf, parentID, locationMap, work)
			if err != nil {
				return uuid.Nil, err
			}
			if id == uuid.Nil {
				location, err := work.CreateContainer(ctx, gid, repo.EntityCreate{
					ParentID: parentID, Name: name, ImportRef: leaf.ImportRef,
				})
				if err != nil {
					return uuid.Nil, err
				}
				id = location.ID
				locationMap.put(id, parentID, name)
			} else if err := work.Patch(ctx, gid, id, repo.EntityPatch{ImportRef: &leaf.ImportRef}); err != nil {
				return uuid.Nil, err
			}
			return id, nil
		}
		matches := locationMap.children(parentID, name)
		switch len(matches) {
		case 0:
			location, err := work.CreateContainer(ctx, gid, repo.EntityCreate{ParentID: parentID, Name: name})
			if err != nil {
				return uuid.Nil, err
			}
			locationMap.put(location.ID, parentID, name)
			parentID = location.ID
		case 1:
			parentID = matches[0]
		default:
			return uuid.Nil, fmt.Errorf("ambiguous CSV location path %q; supply HB.location_import_ref", serializeLocation(row.Location))
		}
	}
	return parentID, nil
}

type inheritedLocResult struct {
	locID    uuid.UUID
	hasCycle bool
}

func (svc *EntityService) patchCSVParentRefs(
	ctx context.Context,
	gid uuid.UUID,
	rows []reporting.ExportCSVRow,
	rowLocationIDs map[string]uuid.UUID,
	work *repo.InventoryCSVTransaction,
) error {
	rowByRef := make(map[string]reporting.ExportCSVRow, len(rows))
	needsPatch := false
	for _, row := range rows {
		if row.ImportRef != "" {
			rowByRef[row.ImportRef] = row
			if row.ParentImportRef != "" {
				needsPatch = true
			}
		}
	}
	if !needsPatch {
		return nil
	}

	// Load the group's raw parent/type graph in a single query. GetAll eager-
	// loads Parent and EntityType without calling resolveEntityLocation per row,
	// avoiding O(N * depth) ancestor queries when walking omitted intermediates.
	allEntities, err := work.GetAll(ctx, gid)
	if err != nil {
		return err
	}
	entityByRef := make(map[string]repo.EntityOut, len(allEntities))
	entityByID := make(map[uuid.UUID]repo.EntityOut, len(allEntities))
	for _, ent := range allEntities {
		entityByID[ent.ID] = ent
		if ent.ImportRef != "" {
			entityByRef[ent.ImportRef] = ent
		}
	}
	memo := make(map[uuid.UUID]inheritedLocResult, len(rows))
	getByRef := func(ref string) (repo.EntityOut, error) {
		ent, ok := entityByRef[ref]
		if !ok {
			return repo.EntityOut{}, ErrNotFound
		}
		return ent, nil
	}
	getByID := func(id uuid.UUID) (repo.EntityOut, error) {
		ent, ok := entityByID[id]
		if !ok {
			return repo.EntityOut{}, ErrNotFound
		}
		return ent, nil
	}

	for i := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := rows[i]
		if row.EntityKind == csvLocationKind && row.ParentImportRef != "" {
			return fmt.Errorf("location %q cannot have an item parent reference", row.Name)
		}
		if row.ImportRef == "" || row.ParentImportRef == "" {
			continue
		}

		child, err := getByRef(row.ImportRef)
		if err != nil {
			return fmt.Errorf("error resolving child entity with ref %q: %w", row.ImportRef, err)
		}

		parent, err := getByRef(row.ParentImportRef)
		if err != nil {
			return fmt.Errorf("error resolving parent entity with ref %q: %w", row.ParentImportRef, err)
		}

		if child.ID == parent.ID {
			return fmt.Errorf("invalid parent relationship: item %q cannot be its own parent", row.ImportRef)
		}

		patch := repo.EntityPatch{ParentID: parent.ID}
		parentIsLocation := parent.EntityType != nil && parent.EntityType.IsLocation
		if childLocID := rowLocationIDs[row.ImportRef]; childLocID != uuid.Nil && !parentIsLocation {
			res, err := svc.resolveCSVInheritedLocation(ctx, row, child.ID, rowByRef, rowLocationIDs, getByRef, getByID, memo)
			if err != nil {
				return err
			}
			if !res.hasCycle && childLocID != res.locID {
				patch.LocationID = childLocID
			}
		}

		if err := work.Patch(ctx, gid, child.ID, patch); err != nil {
			return fmt.Errorf("error setting the parent of entity with ref %q: %w", row.ImportRef, err)
		}
	}

	return nil
}

// resolveCSVInheritedLocation finds the nearest location ancestor that row
// would inherit from its CSV parent chain, ignoring intermediate item location
// overrides. It consults rowByRef whenever the walk reaches an ancestor present
// in the CSV (even after crossing omitted persisted entities) and memoizes
// results per entity ID so long acyclic chains run in O(N) total work.
func (svc *EntityService) resolveCSVInheritedLocation(
	ctx context.Context,
	row reporting.ExportCSVRow,
	childID uuid.UUID,
	rowByRef map[string]reporting.ExportCSVRow,
	rowLocationIDs map[string]uuid.UUID,
	getByRef func(ref string) (repo.EntityOut, error),
	getByID func(id uuid.UUID) (repo.EntityOut, error),
	memo map[uuid.UUID]inheritedLocResult,
) (inheritedLocResult, error) {
	seenRefs := map[string]bool{row.ImportRef: true}
	seenIDs := map[uuid.UUID]bool{childID: true}
	var path []uuid.UUID
	cachePath := func(res inheritedLocResult) inheritedLocResult {
		for _, id := range path {
			memo[id] = res
		}
		return res
	}

	curRef := row.ParentImportRef
	var curEnt *repo.EntityOut

	for {
		if err := ctx.Err(); err != nil {
			return inheritedLocResult{}, err
		}
		var ent repo.EntityOut
		var ref string
		switch {
		case curRef != "":
			if seenRefs[curRef] {
				return cachePath(inheritedLocResult{hasCycle: true}), nil
			}
			seenRefs[curRef] = true
			var err error
			ent, err = getByRef(curRef)
			if err != nil {
				if ctx.Err() != nil {
					return inheritedLocResult{}, ctx.Err()
				}
				return inheritedLocResult{}, nil
			}
			ref = curRef
		case curEnt != nil:
			if curEnt.Parent == nil {
				return cachePath(inheritedLocResult{}), nil
			}
			next, err := getByID(curEnt.Parent.ID)
			if err != nil {
				if ctx.Err() != nil {
					return inheritedLocResult{}, ctx.Err()
				}
				return inheritedLocResult{}, nil
			}
			ent = next
			ref = ent.ImportRef
			if ref != "" {
				if seenRefs[ref] {
					return cachePath(inheritedLocResult{hasCycle: true}), nil
				}
				seenRefs[ref] = true
			}
		default:
			return cachePath(inheritedLocResult{}), nil
		}

		if cached, ok := memo[ent.ID]; ok {
			return cachePath(cached), nil
		}
		if seenIDs[ent.ID] {
			return cachePath(inheritedLocResult{hasCycle: true}), nil
		}
		seenIDs[ent.ID] = true
		path = append(path, ent.ID)

		if ent.EntityType != nil && ent.EntityType.IsLocation {
			return cachePath(inheritedLocResult{locID: ent.ID}), nil
		}
		if ref != "" {
			if pr, ok := rowByRef[ref]; ok {
				if pr.ParentImportRef != "" {
					curRef = pr.ParentImportRef
					curEnt = nil
					continue
				}
				return cachePath(inheritedLocResult{locID: rowLocationIDs[ref]}), nil
			}
		}

		curRef = ""
		curEnt = &ent
	}
}

// WriteCSV streams inventory records without retaining a second copy of the export.
func (svc *EntityService) WriteCSV(ctx context.Context, gid uuid.UUID, hbURL string, dst io.Writer) error {
	items, err := svc.repo.Entities.GetAll(ctx, gid)
	if err != nil {
		return err
	}
	return reporting.WriteItemsCSV(ctx, dst, items, gid, svc.repo, hbURL)
}

func (svc *EntityService) ExportCSV(ctx context.Context, gid uuid.UUID, hbURL string) ([][]string, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	loadCtx, loadSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.load")
	items, err := svc.repo.Entities.GetAll(loadCtx, gid)
	if err != nil {
		recordServiceSpanError(loadSpan, err)
		loadSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(items)))
	loadSpan.End()
	span.SetAttributes(attribute.Int("entities.count", len(items)))

	readCtx, readSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.readItems")
	sheet := reporting.IOSheet{}
	err = sheet.ReadItems(readCtx, items, gid, svc.repo, hbURL)
	if err != nil {
		recordServiceSpanError(readSpan, err)
		readSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	readSpan.End()

	_, csvSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportCSV.encode")
	defer csvSpan.End()
	rows, err := sheet.CSV()
	if err != nil {
		recordServiceSpanError(csvSpan, err)
		recordServiceSpanError(span, err)
		return nil, err
	}
	csvSpan.SetAttributes(attribute.Int("rows.count", len(rows)))
	return rows, nil
}

func (svc *EntityService) ExportBillOfMaterialsCSV(ctx context.Context, gid uuid.UUID) ([]byte, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	loadCtx, loadSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV.load")
	items, err := svc.repo.Entities.GetAll(loadCtx, gid)
	if err != nil {
		recordServiceSpanError(loadSpan, err)
		loadSpan.End()
		recordServiceSpanError(span, err)
		return nil, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(items)))
	loadSpan.End()
	span.SetAttributes(attribute.Int("entities.count", len(items)))

	_, encodeSpan := entityServiceTracer().Start(ctx, "service.EntityService.ExportBillOfMaterialsCSV.encode")
	defer encodeSpan.End()
	out, err := reporting.BillOfMaterialsCSV(items)
	if err != nil {
		recordServiceSpanError(encodeSpan, err)
		recordServiceSpanError(span, err)
		return nil, err
	}
	encodeSpan.SetAttributes(attribute.Int("bytes.size", len(out)))
	return out, nil
}

// A sync parent can clear child overrides on save. Resolve the final tree
// after all parent changes, then restore matched rows from the top down.
func (svc *EntityService) finishCSVLocations(ctx context.Context, gid uuid.UUID, rows []reporting.ExportCSVRow, saved map[uuid.UUID]uuid.UUID, locations map[string]uuid.UUID, work *repo.InventoryCSVTransaction) error {
	if err := svc.patchCSVParentRefs(ctx, gid, rows, locations, work); err != nil {
		return err
	}
	if len(saved) == 0 {
		return nil
	}
	all, err := work.GetAll(ctx, gid)
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]repo.EntityOut{}
	for _, item := range all {
		byID[item.ID] = item
	}
	ancestors := map[uuid.UUID]uuid.UUID{}
	done := map[uuid.UUID]bool{}
	var restore func(uuid.UUID) error
	restore = func(id uuid.UUID) error {
		if complete, seen := done[id]; seen {
			if !complete {
				return fmt.Errorf("cyclic CSV placement at %s", id)
			}
			return nil
		}
		done[id] = false
		item := byID[id]
		var inherited uuid.UUID
		if p := item.Parent; p != nil {
			parent := byID[p.ID]
			if parent.EntityType != nil && parent.EntityType.IsLocation {
				inherited = p.ID
			} else {
				if err := restore(p.ID); err != nil {
					return err
				}
				inherited = ancestors[p.ID]
			}
		}
		ancestors[id] = inherited
		done[id] = true
		desired, matched := saved[id]
		if !matched || item.Parent == nil {
			return nil
		}
		if loc, ok := locations[item.ImportRef]; ok {
			desired = loc
		}
		if inherited == desired || inherited == item.Parent.ID {
			desired = uuid.Nil
		}
		current, err := work.GetOneByGroup(ctx, gid, id)
		if err != nil {
			return err
		}
		if (current.LocationID == nil && desired == uuid.Nil) || (current.LocationID != nil && *current.LocationID == desired) {
			return nil
		}
		update, err := current.AsUpdate()
		if err != nil {
			return err
		}
		update.LocationID = desired
		err = work.UpdateByGroup(ctx, gid, update)
		return err
	}
	for id := range saved {
		if err := restore(id); err != nil {
			return err
		}
	}
	return nil
}

func (svc *EntityService) applyCSVRow(ctx context.Context, gid uuid.UUID, sheet *reporting.IOSheet, index int, item repo.EntityOut, tags []uuid.UUID, location uuid.UUID, work *repo.InventoryCSVTransaction) error {
	update, err := sheet.Overlay(index, item)
	if err != nil {
		return err
	}
	if sheet.Has("HB.tags|HB.labels|" + reporting.CSVTagsJSON) {
		update.TagIDs = tags
	}
	// With no parent column, keep an item parent. The final pass compares
	// the supplied physical location with the inherited one.
	if csvHasLocation(sheet) && (sheet.Has("HB.parent_import_ref") || item.Parent == nil || (item.Parent.EntityType != nil && item.Parent.EntityType.IsLocation)) {
		update.ParentID = location
		update.LocationID = uuid.Nil
	}
	err = work.UpdateByGroup(ctx, gid, update)
	return err
}

func (svc *EntityService) SaveCable(ctx Context, id uuid.UUID, in repo.CableSave) (repo.CableDetail, error) {
	return svc.repo.Entities.SaveCable(ctx, ctx.GID, id, in, svc.autoIncrementAssetID)
}

func (svc *EntityService) CutCable(ctx Context, id uuid.UUID, in repo.CableCut) (cables.CutPlan, error) {
	return svc.repo.Entities.CutCable(ctx, ctx.GID, id, in, svc.autoIncrementAssetID, svc.currencies)
}

func (svc *EntityService) BatchCables(ctx Context, id uuid.UUID, in repo.CableBatch) (repo.CableBatchPlan, error) {
	return svc.repo.Entities.BatchCables(ctx, ctx.GID, id, in, svc.autoIncrementAssetID, svc.currencies)
}

func (svc *EntityService) preflightCableCSV(ctx context.Context, gid uuid.UUID, sheet *reporting.IOSheet, work *repo.InventoryCSVTransaction) error {
	type assignment struct {
		profiled bool
		id       uuid.UUID
	}
	seen := map[repo.AssetID]assignment{}
	for i, row := range sheet.Rows {
		var item repo.EntityOut
		if row.ImportRef != "" {
			existing, err := work.GetByRef(ctx, gid, row.ImportRef)
			if err != nil && !ent.IsNotFound(err) {
				return err
			}
			if err == nil {
				item = existing
				if !sheet.Has("HB.archived") {
					row.Archived = item.Archived
				}
				if !sheet.Has("HB.sold_date|HB.sold_time") {
					row.SoldDate = item.SoldDate
				}
			}
		}
		asset := row.AssetID
		if asset.Nil() {
			asset = item.AssetID
		}
		changed := asset
		if item.AssetID == asset {
			changed = 0
		}
		profiled, err := work.PreflightCableEdit(ctx, gid, item.ID, changed, row.Archived || !row.SoldDate.Time().IsZero())
		if err != nil {
			return fmt.Errorf("CSV row %d: %w", i+2, err)
		}
		if asset.Nil() {
			continue
		}
		if prev, ok := seen[asset]; ok && prev.id != item.ID && (prev.profiled || profiled) {
			return fmt.Errorf("CSV row %d: %w", i+2, repo.ErrCableAsset)
		}
		seen[asset] = assignment{profiled, item.ID}
	}
	return nil
}
