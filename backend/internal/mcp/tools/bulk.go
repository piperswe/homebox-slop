package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func (e *Env) maxBulkItems() int {
	if e.Config.MaxBulkActionItems > 0 {
		return e.Config.MaxBulkActionItems
	}
	return 500
}

type bulkItemResult struct {
	RetryAfterSeconds int            `json:"retryAfterSeconds,omitempty"`
	Index             int            `json:"index"`
	ID                string         `json:"id,omitempty"`
	AssetID           string         `json:"assetId,omitempty"`
	Status            string         `json:"status"`
	Error             string         `json:"error,omitempty"`
	Code              string         `json:"code,omitempty"`
	Conflict          bool           `json:"conflict,omitempty"`
	Item              map[string]any `json:"item,omitempty"`
}

func summarizeBulkResults(dryRun bool, maxItems int, results []bulkItemResult) map[string]any {
	var succeeded, failed, conflicts, skipped int
	for _, r := range results {
		switch r.Status {
		case "ok", "created", "updated", "tagged", "moved", "would_create", "would_update", "would_tag", "would_move":
			succeeded++
		case "skipped", "already_exists", "unchanged":
			skipped++
		case errCodeConflict:
			conflicts++
			failed++
		default:
			failed++
		}
	}
	return map[string]any{
		keyDryRun:   dryRun,
		"limit":     maxItems,
		keyTotal:    len(results),
		"succeeded": succeeded,
		"skipped":   skipped,
		"conflicts": conflicts,
		"failed":    failed,
		"results":   results,
	}
}

func errorCodeFrom(err error) (string, bool) {
	var se *StructuredError
	if errors.As(err, &se) {
		return se.Code, se.Code == errCodeConflict
	}
	return errCodeError, false
}

func batchCreateItem(sc services.Context, env *Env, index int, args map[string]any, dryRun bool) bulkItemResult {
	var item repo.EntityOut
	var err error
	status := "created"
	if dryRun {
		item, status, err = previewBatchCreateItem(sc, env, args)
	} else {
		var replayed bool
		item, replayed, err = createItemWithFullArgs(sc, env, args)
		if replayed {
			status = "already_exists"
		}
		var structured *StructuredError
		if errors.As(err, &structured) && structured.Code == errCodeValidation {
			// A batch replay historically takes precedence over validating its DTO.
			if existing, lookupErr := findBatchCreateReplay(sc, env, args); !ent.IsNotFound(lookupErr) {
				item, status, err = existing, "already_exists", lookupErr
			}
		}
	}
	if err != nil {
		code, conflict := errorCodeFrom(err)
		row := bulkItemResult{Index: index, Status: errCodeError, Code: code, Conflict: conflict, Error: err.Error()}
		var structured *StructuredError
		if errors.As(err, &structured) {
			row.RetryAfterSeconds = structured.RetryAfterSeconds
		}
		return row
	}
	row := bulkItemResult{Index: index, Status: status}
	if item.ID != uuid.Nil {
		row.ID, row.AssetID = item.ID.String(), item.AssetID.String()
	}
	return row
}

func previewBatchCreateItem(sc services.Context, env *Env, args map[string]any) (repo.EntityOut, string, error) {
	if existing, err := findBatchCreateReplay(sc, env, args); !ent.IsNotFound(err) {
		return existing, "already_exists", err
	}
	if _, _, err := validateCreateItemWithFullArgs(args); err != nil {
		return repo.EntityOut{}, "", NewStructuredError(errCodeValidation, err.Error())
	}
	return repo.EntityOut{}, "would_create", nil
}

func findBatchCreateReplay(sc services.Context, env *Env, args map[string]any) (repo.EntityOut, error) {
	ref, _ := getString(args, "importRef")
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return repo.EntityOut{}, &ent.NotFoundError{}
	}
	item, err := env.Repos.Entities.GetByRef(sc.Context, sc.GID, ref)
	return item, itemCreateError(err, ref)
}

func applyTagDelta(existing []repo.TagSummary, addIDs, removeIDs []uuid.UUID) []uuid.UUID {
	rm := make(map[uuid.UUID]bool, len(removeIDs))
	for _, id := range removeIDs {
		rm[id] = true
	}
	seen := make(map[uuid.UUID]bool, len(existing)+len(addIDs))
	out := make([]uuid.UUID, 0, len(existing)+len(addIDs))
	for _, t := range existing {
		if !rm[t.ID] && !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, t.ID)
		}
	}
	for _, id := range addIDs {
		if !rm[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func applyExtendedItemArgs(args map[string]any, existing repo.EntityOut, upd *repo.EntityUpdate) error {
	clean := make(map[string]any, len(args))
	for k, v := range args {
		switch k {
		case keyIfUpdatedAt, "addTagIds", "removeTagIds", "fieldsUpsert":
			continue
		default:
			clean[k] = v
		}
	}
	if err := applyItemUpdate(clean, existing, upd); err != nil {
		return err
	}

	// Explicit null on estimatedMarketValue clears it to nil (distinct from 0).
	if v, has := args[keyEstimatedMarketValue]; has && v == nil {
		upd.EstimatedMarketValue = nil
	}
	// Explicit empty string or null clears estimatedMarketValueDate.
	if v, has := args[keyEstimatedMarketValueDate]; has && (v == nil || v == "") {
		upd.EstimatedMarketValueDate = repo.EntityUpdate{}.EstimatedMarketValueDate
	}

	addTags, err := parseUUIDSlice(args, "addTagIds")
	if err != nil {
		return NewStructuredError(errCodeValidation, err.Error())
	}
	removeTags, err := parseUUIDSlice(args, "removeTagIds")
	if err != nil {
		return NewStructuredError(errCodeValidation, err.Error())
	}
	if len(addTags) > 0 || len(removeTags) > 0 {
		if _, hasReplace := args[keyTagIDs]; !hasReplace {
			upd.TagIDs = applyTagDelta(existing.Tags, addTags, removeTags)
		}
	}

	if rawUpserts, ok := args["fieldsUpsert"].([]any); ok && len(rawUpserts) > 0 {
		ops := make([]map[string]any, 0, len(rawUpserts))
		for i, elem := range rawUpserts {
			m, ok := elem.(map[string]any)
			if !ok {
				return NewStructuredError(errCodeValidation, fmt.Sprintf("fieldsUpsert[%d] must be an object", i))
			}
			ops = append(ops, m)
		}
		nextFields, err := applyCustomFieldUpsert(upd.Fields, ops)
		if err != nil {
			return err
		}
		upd.Fields = nextFields
	}

	return validate.Check(upd)
}

func bulkTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "items_batch_get",
			Description: "Fetch multiple items or locations by UUID and/or asset ID in a single call with per-record results.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"ids":      propStrArray("Entity UUIDs to fetch", 0),
				"assetIds": propStrArray("Homebox asset IDs (e.g. '000-001') to fetch", 0),
				"view":     propEnum("Record detail level: summary or full (default full)", "summary", "full"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				ids, err := getStringSlice(args, "ids")
				if err != nil {
					return nil, err
				}
				assetIDs, err := getStringSlice(args, "assetIds")
				if err != nil {
					return nil, err
				}
				if len(ids)+len(assetIDs) == 0 {
					return nil, NewStructuredError(errCodeValidation, "provide at least one entry in ids or assetIds")
				}
				if len(ids)+len(assetIDs) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(ids)+len(assetIDs), maxItems))
				}
				view, _ := getString(args, "view")
				if view == "" {
					view = "full"
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				byAsset := map[repo.AssetID][]repo.EntityOut{}
				for _, e := range entities {
					if e.AssetID > 0 {
						byAsset[e.AssetID] = append(byAsset[e.AssetID], e)
					}
				}

				results := make([]bulkItemResult, 0, len(ids)+len(assetIDs))
				idx := 0
				for _, rawID := range ids {
					parsed, pErr := uuid.Parse(rawID)
					if pErr != nil {
						results = append(results, bulkItemResult{Index: idx, ID: rawID, Status: errCodeError, Code: errCodeValidation, Error: "invalid UUID"})
						idx++
						continue
					}
					entOut, ok := byID[parsed]
					if !ok {
						results = append(results, bulkItemResult{Index: idx, ID: rawID, Status: errCodeError, Code: errCodeNotFound, Error: "entity not found"})
						idx++
						continue
					}
					results = append(results, bulkItemResult{
						Index:   idx,
						ID:      entOut.ID.String(),
						AssetID: entOut.AssetID.String(),
						Status:  "ok",
						Item:    formatEntityView(entOut, byID, view, nil),
					})
					idx++
				}
				for _, rawAid := range assetIDs {
					aid, ok := parsePositiveAssetID(rawAid)
					if !ok {
						results = append(results, bulkItemResult{Index: idx, AssetID: rawAid, Status: errCodeError, Code: errCodeValidation, Error: "invalid asset ID"})
						idx++
						continue
					}
					matches := byAsset[aid]
					if len(matches) == 0 {
						results = append(results, bulkItemResult{Index: idx, AssetID: rawAid, Status: errCodeError, Code: errCodeNotFound, Error: "asset ID not found"})
						idx++
						continue
					}
					if len(matches) > 1 {
						results = append(results, bulkItemResult{Index: idx, AssetID: rawAid, Status: errCodeError, Code: "ambiguous_match", Error: fmt.Sprintf("multiple (%d) entities share asset ID %s", len(matches), rawAid)})
						idx++
						continue
					}
					entOut := matches[0]
					results = append(results, bulkItemResult{
						Index:   idx,
						ID:      entOut.ID.String(),
						AssetID: entOut.AssetID.String(),
						Status:  "ok",
						Item:    formatEntityView(entOut, byID, view, nil),
					})
					idx++
				}
				return summarizeBulkResults(false, maxItems, results), nil
			},
		},
		{
			Name:        "items_batch_create",
			Description: "Create multiple items in a single batch with per-record success/error reporting, dryRun support, and optional idempotency via importRef.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyDryRun: propBool("When true, validate and report what would be created without writing"),
				keyItems: map[string]any{
					"type": schemaTypeArray,
					keyItems: map[string]any{
						"type":                        schemaTypeObject,
						schemaKeyAdditionalProperties: false,
						schemaKeyProperties: map[string]any{
							"name":                               propStr("Item name (required)"),
							keyDescription:                       propStr(""),
							keyQuantity:                          propNum("Default 1"),
							keyParentID:                          propSafeID(""),
							keyLocationID:                        propSafeID(""),
							keyEntityTypeID:                      propSafeID(""),
							keySerialNumber:                      propStr(""),
							keyModelNumber:                       propStr(""),
							keyManufacturer:                      propStr(""),
							keyPurchasePrice:                     propNum(""),
							keyPurchaseFrom:                      propStr(""),
							keyPurchaseDate:                      propStr("YYYY-MM-DD"),
							keyEstimatedMarketValue:              propNullableNum("Whole-record value (null clears; 0 is valid)"),
							keyEstimatedMarketValueDate:          propStr("YYYY-MM-DD"),
							keyEstimatedMarketValueJustification: propStr(""),
							keyNotes:                             propStr(""),
							keyInsured:                           propBool(""),
							keyArchived:                          propBool(""),
							keyLifetimeWarranty:                  propBool(""),
							keyWarrantyDetails:                   propStr(""),
							keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
							"importRef":                          propStr("Optional idempotency key; existing record with same importRef is skipped/returned instead of duplicated"),
							keyTagIDs:                            propStrArray("Tag UUIDs", 0),
						},
						requiredKey: []string{"name"},
					},
				},
			}, keyItems),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				dryRun, _ := getBool(args, keyDryRun)
				rawItems, ok := args[keyItems].([]any)
				if !ok || len(rawItems) == 0 {
					return nil, NewStructuredError(errCodeValidation, "items must be a non-empty array")
				}
				if len(rawItems) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(rawItems), maxItems))
				}

				results := make([]bulkItemResult, 0, len(rawItems))
				for i, elem := range rawItems {
					m, ok := elem.(map[string]any)
					if !ok {
						results = append(results, bulkItemResult{Index: i, Status: errCodeError, Code: errCodeValidation, Error: "item must be an object"})
						continue
					}
					results = append(results, batchCreateItem(sc, env, i, m, dryRun))
				}
				return summarizeBulkResults(dryRun, maxItems, results), nil
			},
		},
		{
			Name:        "items_batch_update",
			Description: "Partially update multiple items by ID without overwriting unrelated fields. Supports dryRun, per-item ifUpdatedAt optimistic concurrency, tag deltas, custom field upserts, and valuation updates.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyDryRun: propBool("When true, validate and check conflicts without writing"),
				"updates": map[string]any{
					"type": schemaTypeArray,
					keyItems: map[string]any{
						"type":                        schemaTypeObject,
						schemaKeyAdditionalProperties: false,
						schemaKeyProperties: map[string]any{
							"id":                                 propSafeID("Entity UUID"),
							keyIfUpdatedAt:                       propStr("Optional optimistic concurrency precondition (RFC3339)"),
							"name":                               propStr(""),
							keyDescription:                       propStr(""),
							keyQuantity:                          propNum(""),
							keyInsured:                           propBool(""),
							keyArchived:                          propBool(""),
							"confirmGarageResume":                propBool("Confirm pending work was reviewed before returning a vehicle to Active"),
							keySerialNumber:                      propStr(""),
							keyModelNumber:                       propStr(""),
							keyManufacturer:                      propStr(""),
							keyPurchasePrice:                     propNum(""),
							keyPurchaseFrom:                      propStr(""),
							keyPurchaseDate:                      propStr("YYYY-MM-DD"),
							keyEstimatedMarketValue:              propNullableNum("Whole-record value (null clears; 0 sets zero)"),
							keyEstimatedMarketValueDate:          propNullableStr("YYYY-MM-DD (empty/null clears)"),
							keyEstimatedMarketValueJustification: propStr(""),
							keyNotes:                             propStr(""),
							keyLifetimeWarranty:                  propBool(""),
							keyWarrantyDetails:                   propStr(""),
							keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
							"soldDate":                           propStr("YYYY-MM-DD"),
							"soldTo":                             propStr(""),
							"soldPrice":                          propNum(""),
							"soldNotes":                          propStr(""),
							keyParentID:                          propSafeID(""),
							keyLocationID:                        propSafeID(""),
							keyEntityTypeID:                      propSafeID(""),
							keyTagIDs:                            propStrArray("Replace all tags with this list", 0),
							"addTagIds":                          propStrArray("Add these tag UUIDs without removing others", 0),
							"removeTagIds":                       propStrArray("Remove these tag UUIDs without removing others", 0),
							"fieldsUpsert": map[string]any{
								"type":   schemaTypeArray,
								keyItems: map[string]any{"type": schemaTypeObject},
							},
						},
						requiredKey: []string{"id"},
					},
				},
			}, "updates"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				dryRun, _ := getBool(args, keyDryRun)
				rawUpdates, ok := args["updates"].([]any)
				if !ok || len(rawUpdates) == 0 {
					return nil, NewStructuredError(errCodeValidation, "updates must be a non-empty array")
				}
				if len(rawUpdates) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(rawUpdates), maxItems))
				}

				results := make([]bulkItemResult, 0, len(rawUpdates))
				for i, elem := range rawUpdates {
					m, ok := elem.(map[string]any)
					if !ok {
						results = append(results, bulkItemResult{Index: i, Status: errCodeError, Code: errCodeValidation, Error: "update must be an object"})
						continue
					}
					id, err := requireUUID(m, "id")
					if err != nil {
						results = append(results, bulkItemResult{Index: i, Status: errCodeError, Code: errCodeValidation, Error: err.Error()})
						continue
					}
					existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeNotFound, Error: err.Error()})
						continue
					}
					if err := checkIfUpdatedAt(m, existing.UpdatedAt); err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeConflict, Code: errCodeConflict, Conflict: true, Error: err.Error()})
						continue
					}
					upd, err := existing.AsUpdate()
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeError, Error: err.Error()})
						continue
					}
					if err := applyExtendedItemArgs(m, existing, &upd); err != nil {
						code, conf := errorCodeFrom(err)
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: code, Conflict: conf, Error: err.Error()})
						continue
					}
					if dryRun {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), AssetID: existing.AssetID.String(), Status: "would_update"})
						continue
					}
					saved, err := updateVersionedItem(ctx, env, sc.GID, existing, upd)
					if err != nil {
						code, conflict := errorCodeFrom(err)
						status := errCodeError
						if conflict {
							status = errCodeConflict
						}
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: status, Code: code, Conflict: conflict, Error: err.Error()})
						continue
					}
					results = append(results, bulkItemResult{Index: i, ID: saved.ID.String(), AssetID: saved.AssetID.String(), Status: "updated"})
				}
				return summarizeBulkResults(dryRun, maxItems, results), nil
			},
		},
		{
			Name:        "items_batch_tag",
			Description: "Batch apply and/or remove tags across multiple items with per-record status and dryRun support.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"ids":          propStrArray("Item UUIDs", 0),
				"addTagIds":    propStrArray("Tag UUIDs to add", 0),
				"removeTagIds": propStrArray("Tag UUIDs to remove", 0),
				keyDryRun:      propBool("When true, report changes without writing"),
			}, "ids"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				dryRun, _ := getBool(args, keyDryRun)
				ids, err := parseUUIDSlice(args, "ids")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if len(ids) == 0 {
					return nil, NewStructuredError(errCodeValidation, "ids must be non-empty")
				}
				if len(ids) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(ids), maxItems))
				}
				addIDs, err := parseUUIDSlice(args, "addTagIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				rmIDs, err := parseUUIDSlice(args, "removeTagIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if len(addIDs) == 0 && len(rmIDs) == 0 {
					return nil, NewStructuredError(errCodeValidation, "provide addTagIds and/or removeTagIds")
				}
				// Verify all referenced tags belong to caller's group.
				for _, tid := range append(slices.Clone(addIDs), rmIDs...) {
					if _, err := env.Repos.Tags.GetOneByGroup(ctx, sc.GID, tid); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("tag %s not found in current group", tid))
					}
				}

				results := make([]bulkItemResult, 0, len(ids))
				for i, id := range ids {
					existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeNotFound, Error: err.Error()})
						continue
					}
					nextTags := applyTagDelta(existing.Tags, addIDs, rmIDs)
					oldSet := map[uuid.UUID]bool{}
					for _, t := range existing.Tags {
						oldSet[t.ID] = true
					}
					changed := len(nextTags) != len(existing.Tags)
					if !changed {
						for _, tid := range nextTags {
							if !oldSet[tid] {
								changed = true
								break
							}
						}
					}
					if !changed {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "unchanged"})
						continue
					}
					if dryRun {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "would_tag"})
						continue
					}
					if err := env.Repos.Entities.Patch(ctx, sc.GID, id, repo.EntityPatch{ID: id, TagIDs: nextTags}); err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeError, Error: err.Error()})
						continue
					}
					results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "tagged"})
				}
				return summarizeBulkResults(dryRun, maxItems, results), nil
			},
		},
		{
			Name:        "items_batch_move",
			Description: "Batch move items to a target parent location/item (and optional locationId override) with cycle protection and dryRun support.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"ids":         propStrArray("Entity UUIDs to move", 0),
				keyParentID:   propSafeID("Target parent location or item UUID"),
				keyLocationID: propSafeID("Optional explicit location UUID when parentId is another item"),
				keyDryRun:     propBool("When true, validate moves without writing"),
			}, "ids"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				dryRun, _ := getBool(args, keyDryRun)
				ids, err := parseUUIDSlice(args, "ids")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if len(ids) == 0 {
					return nil, NewStructuredError(errCodeValidation, "ids must be non-empty")
				}
				if len(ids) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(ids), maxItems))
				}
				var parentID, locID uuid.UUID
				if _, has := getString(args, keyParentID); has {
					parentID, err = requireUUID(args, keyParentID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
				}
				if _, has := getString(args, keyLocationID); has {
					locID, err = requireUUID(args, keyLocationID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
				}
				if parentID == uuid.Nil && locID == uuid.Nil {
					return nil, NewStructuredError(errCodeValidation, "provide parentId and/or locationId")
				}
				if parentID != uuid.Nil {
					if _, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, parentID); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("parentId %s not found in current group", parentID))
					}
				}
				if locID != uuid.Nil {
					if _, err := requireLocation(ctx, env, sc.GID, locID); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("locationId %s is not a valid location in current group", locID))
					}
				}
				allEnts, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(allEnts)

				results := make([]bulkItemResult, 0, len(ids))
				for i, id := range ids {
					existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeNotFound, Error: "entity not found"})
						continue
					}
					if parentID == id || (parentID != uuid.Nil && isUnder(byID, byID[parentID], id)) {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeValidation, Error: "an entity cannot be placed inside itself or something it contains"})
						continue
					}
					if dryRun {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "would_move"})
						continue
					}
					upd, err := existing.AsUpdate()
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeError, Error: err.Error()})
						continue
					}
					moveArgs := map[string]any{}
					if parentID != uuid.Nil {
						moveArgs[keyParentID] = parentID.String()
					}
					if locID != uuid.Nil {
						moveArgs[keyLocationID] = locID.String()
					}
					if err := applyItemUpdate(moveArgs, existing, &upd); err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeValidation, Error: err.Error()})
						continue
					}
					if _, err := updateVersionedItem(ctx, env, sc.GID, existing, upd); err != nil {
						code, conflict := errorCodeFrom(err)
						status := errCodeError
						if conflict {
							status = errCodeConflict
						} else if code == errCodeError {
							code = errCodeValidation
						}
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: status, Code: code, Conflict: conflict, Error: err.Error()})
						continue
					}
					results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "moved"})
				}
				return summarizeBulkResults(dryRun, maxItems, results), nil
			},
		},
		{
			Name:        "items_batch_set_valuation",
			Description: "Batch update estimatedMarketValue (whole-record value; null clears, 0 sets zero), estimatedMarketValueDate, and justification with dryRun and optional ifUpdatedAt preconditions.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyDryRun: propBool("When true, validate and check conflicts without writing"),
				"entries": map[string]any{
					"type": schemaTypeArray,
					keyItems: map[string]any{
						"type":                        schemaTypeObject,
						schemaKeyAdditionalProperties: false,
						schemaKeyProperties: map[string]any{
							"id":                                 propSafeID("Entity UUID"),
							keyIfUpdatedAt:                       propStr("Optional optimistic concurrency precondition (RFC3339)"),
							keyEstimatedMarketValue:              propNullableNum("Whole-record value (null clears; 0 sets zero)"),
							keyEstimatedMarketValueDate:          propNullableStr("YYYY-MM-DD (empty/null clears)"),
							keyEstimatedMarketValueJustification: propStr("Max 1000 chars"),
						},
						requiredKey: []string{"id"},
					},
				},
			}, "entries"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxItems := env.maxBulkItems()
				dryRun, _ := getBool(args, keyDryRun)
				rawEntries, ok := args["entries"].([]any)
				if !ok || len(rawEntries) == 0 {
					return nil, NewStructuredError(errCodeValidation, "entries must be a non-empty array")
				}
				if len(rawEntries) > maxItems {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("batch size %d exceeds max limit %d", len(rawEntries), maxItems))
				}

				results := make([]bulkItemResult, 0, len(rawEntries))
				for i, elem := range rawEntries {
					m, ok := elem.(map[string]any)
					if !ok {
						results = append(results, bulkItemResult{Index: i, Status: errCodeError, Code: errCodeValidation, Error: "entry must be an object"})
						continue
					}
					id, err := requireUUID(m, "id")
					if err != nil {
						results = append(results, bulkItemResult{Index: i, Status: errCodeError, Code: errCodeValidation, Error: err.Error()})
						continue
					}
					existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeNotFound, Error: err.Error()})
						continue
					}
					if err := checkIfUpdatedAt(m, existing.UpdatedAt); err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeConflict, Code: errCodeConflict, Conflict: true, Error: err.Error()})
						continue
					}
					upd, err := existing.AsUpdate()
					if err != nil {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: errCodeError, Error: err.Error()})
						continue
					}
					if err := applyExtendedItemArgs(m, existing, &upd); err != nil {
						code, conf := errorCodeFrom(err)
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: errCodeError, Code: code, Conflict: conf, Error: err.Error()})
						continue
					}
					if dryRun {
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: "would_update"})
						continue
					}
					saved, err := updateVersionedItem(ctx, env, sc.GID, existing, upd)
					if err != nil {
						code, conflict := errorCodeFrom(err)
						status := errCodeError
						if conflict {
							status = errCodeConflict
						}
						results = append(results, bulkItemResult{Index: i, ID: id.String(), Status: status, Code: code, Conflict: conflict, Error: err.Error()})
						continue
					}
					results = append(results, bulkItemResult{Index: i, ID: saved.ID.String(), AssetID: saved.AssetID.String(), Status: "updated"})
				}
				return summarizeBulkResults(dryRun, maxItems, results), nil
			},
		},
	}
}
