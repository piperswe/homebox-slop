package tools

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func itemTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "items_list",
			Description: "List or search items in the current group. Returns items only; set isLocation=true to list locations instead.",
			Write:       false,
			UI:          &ToolUIMeta{ResourceURI: "ui://homebox/inventory-explorer.html"},
			InputSchema: schemaObj(map[string]any{
				"q":                      propStr("Search query text; prefix asset ID with # for exact lookup"),
				keyIsLocation:            propBool("List locations (true) instead of items. Defaults to items only."),
				"parentIds":              propStrArray("Filter by parent location UUIDs", 0),
				keyTagIDs:                propStrArray("Filter by tag UUIDs", 0),
				"entityTypeIds":          propStrArray("Filter by entity type UUIDs", 0),
				"matchAllTags":           propBool("Require all specified tags (AND)"),
				"negateTags":             propBool("Exclude specified tags"),
				"onlyWithoutPhoto":       propBool("Only entities without a photo"),
				"onlyWithPhoto":          propBool("Only entities with a photo"),
				keyIncludeArchived:       propBool("Include archived entities"),
				"sortBy":                 propStr("Sort field"),
				"orderBy":                propStr("Order field"),
				"orderDirection":         propStr("asc or desc"),
				"page":                   propInt("Page number (1-based)", intPtr(1), nil),
				"pageSize":               propInt("Items per page (default 50, max 200)", intPtr(1), intPtr(200)),
				"attachmentQuery":        propStr("Search attachment title, filename or description"),
				"attachmentCategory":     propStr("Category key or custom UUID"),
				"attachmentDescription":  propStr("Description substring"),
				"attachmentDateFrom":     propStr("Earliest attachment date YYYY-MM-DD"),
				"attachmentDateTo":       propStr("Latest attachment date YYYY-MM-DD"),
				"attachmentVersion":      propStr("Attachment version"),
				"attachmentVendor":       propStr("Attachment vendor"),
				"attachmentPlatform":     propStr("Compatibility platform"),
				"attachmentOS":           propStr("Compatibility OS family"),
				"attachmentOSVersion":    propStr("Exact normalized OS version"),
				"attachmentArchitecture": propStr("Compatibility architecture"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				q := repo.EntityQuery{
					IsLocation: getBoolPtr(args, keyIsLocation),
					Page:       1,
					PageSize:   50,
				}
				if s, ok := getString(args, "q"); ok {
					q.Search = s
					if strings.HasPrefix(s, "#") {
						aid, valid := parsePositiveAssetID(strings.TrimPrefix(s, "#"))
						if !valid {
							return nil, NewStructuredError(errCodeValidation, "invalid asset ID")
						}
						q.Search = ""
						q.AssetID = aid
					}
				}
				if s, ok := getString(args, "sortBy"); ok {
					q.OrderBy = s
				}
				if s, ok := getString(args, "orderBy"); ok {
					q.OrderBy = s
				}
				if s, ok := getString(args, "orderDirection"); ok {
					q.OrderDirection = s
				}
				if b, ok := getBool(args, "matchAllTags"); ok {
					q.MatchAllTags = b
				}
				if b, ok := getBool(args, "negateTags"); ok {
					q.NegateTags = b
				}
				if b, ok := getBool(args, "onlyWithoutPhoto"); ok {
					q.OnlyWithoutPhoto = b
				}
				if b, ok := getBool(args, "onlyWithPhoto"); ok {
					q.OnlyWithPhoto = b
				}
				if b, ok := getBool(args, keyIncludeArchived); ok {
					q.IncludeArchived = b
				}
				q.Page, q.PageSize, _, err = inventoryPage(args, 200)
				if err != nil {
					return nil, err
				}
				if ids, err := parseUUIDSlice(args, "parentIds"); err != nil {
					return nil, err
				} else {
					q.ParentIDs = ids
				}
				if ids, err := parseUUIDSlice(args, keyTagIDs); err != nil {
					return nil, err
				} else {
					q.TagIDs = ids
				}
				if ids, err := parseUUIDSlice(args, "entityTypeIds"); err != nil {
					return nil, err
				} else {
					q.EntityTypeIDs = ids
				}
				q.AttachmentQuery, _ = getString(args, "attachmentQuery")
				q.AttachmentCategory, _ = getString(args, "attachmentCategory")
				q.AttachmentDescription, _ = getString(args, "attachmentDescription")
				q.AttachmentDateFrom, _ = getString(args, "attachmentDateFrom")
				q.AttachmentDateTo, _ = getString(args, "attachmentDateTo")
				q.AttachmentVersion, _ = getString(args, "attachmentVersion")
				q.AttachmentVendor, _ = getString(args, "attachmentVendor")
				q.AttachmentPlatform, _ = getString(args, "attachmentPlatform")
				q.AttachmentOS, _ = getString(args, "attachmentOS")
				q.AttachmentOSVersion, _ = getString(args, "attachmentOSVersion")
				q.AttachmentArchitecture, _ = getString(args, "attachmentArchitecture")
				result, err := env.Repos.Entities.QueryByGroup(ctx, sc.GID, q)
				return result, attachmentToolError(err)
			},
		},
		{
			Name:        "items_get",
			Description: "Get full details of a single item or location by UUID.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "items_get_path",
			Description: "Get the logical parent containment path for an item or location (follows parent edges). Set pathType='location' to get the physical location path instead (follows the item's explicit location override or nearest location ancestor).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID("Entity UUID"),
				"pathType": propEnum("Which hierarchy to walk: 'parent' (default, logical containment path) or 'location' (physical location path through explicit location override or nearest location ancestor)", "parent", "location"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				pathType, _ := getString(args, "pathType")
				if pathType == "" || pathType == "parent" {
					return env.Repos.Entities.PathForEntity(ctx, sc.GID, id)
				}
				if pathType != "location" {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("invalid pathType %q: must be 'parent' or 'location'", pathType))
				}
				e, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				targetID := uuid.Nil
				if e.EntityType != nil && e.EntityType.IsLocation {
					targetID = e.ID
				} else if e.Location != nil {
					targetID = e.Location.ID
				}
				if targetID == uuid.Nil {
					return []repo.EntityPath{}, nil
				}
				path, err := env.Repos.Entities.PathForEntity(ctx, sc.GID, targetID)
				if err != nil {
					return nil, err
				}
				if path == nil {
					return []repo.EntityPath{}, nil
				}
				return path, nil
			},
		},
		{
			Name:        "items_create",
			Description: "Create a new item (or entity) in the current group with optional identification, purchase, warranty, valuation (whole-record), sold, and custom field details.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":                               propStr(""),
				keyDescription:                       propStr(""),
				keyQuantity:                          propNum("Default 1"),
				keyParentID:                          propSafeID("Parent location or item UUID"),
				keyLocationID:                        propSafeID("Optional explicit location UUID when parentId is another item"),
				keyEntityTypeID:                      propSafeID("Optional entity type UUID"),
				keySerialNumber:                      propStr(""),
				keyModelNumber:                       propStr(""),
				keyManufacturer:                      propStr(""),
				keyPurchasePrice:                     propNum(""),
				keyPurchasePriceKnown:                propBool(priceKnownDescription),
				keyPurchaseFrom:                      propStr(""),
				keyPurchaseDate:                      propStr("YYYY-MM-DD"),
				keyEstimatedMarketValue:              propNullableNum("Estimated used-market value for the whole record (null to leave unset; 0 is distinct from null)"),
				keyEstimatedMarketValueDate:          propStr("YYYY-MM-DD"),
				keyEstimatedMarketValueJustification: propStr("Max 1000 chars"),
				keyNotes:                             propStr(""),
				keyInsured:                           propBool(""),
				keyArchived:                          propBool(""),
				keyLifetimeWarranty:                  propBool(""),
				keyWarrantyDetails:                   propStr(""),
				keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
				"notifyWarrantyExpiration":           propBool(""),
				"soldDate":                           propStr("YYYY-MM-DD"),
				"soldTo":                             propStr(""),
				keySoldPrice:                         propNum(""),
				keySoldPriceKnown:                    propBool(priceKnownDescription),
				"soldNotes":                          propStr(""),
				"importRef":                          propStr("Optional stable import/idempotency reference"),
				keyTagIDs:                            propStrArray("Tag UUIDs", 0),
				"fields": map[string]any{
					"type":   schemaTypeArray,
					keyItems: map[string]any{"type": schemaTypeObject},
				},
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				created, _, err := createItemWithFullArgs(sc, env, args)
				return created, err
			},
		},
		{
			Name:        "items_update",
			Description: "Update an existing item or entity by UUID. Only provided fields are changed. Supports optional ifUpdatedAt optimistic concurrency precondition. Note: purchasePrice and estimatedMarketValue represent whole-record values.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                                 propSafeID("Entity UUID"),
				keyIfUpdatedAt:                       propStr("Optional optimistic concurrency precondition (RFC3339 updatedAt from prior read)"),
				"name":                               propStr(""),
				keyDescription:                       propStr(""),
				keyQuantity:                          propNum(""),
				keyInsured:                           propBool(""),
				keyArchived:                          propBool(""),
				"confirmGarageResume":                propBool("Confirm pending work was reviewed before returning a vehicle to Active"),
				"syncChildEntityLocations":           propBool(""),
				keySerialNumber:                      propStr(""),
				keyModelNumber:                       propStr(""),
				keyManufacturer:                      propStr(""),
				keyPurchasePrice:                     propNum(""),
				keyPurchasePriceKnown:                propBool(priceKnownDescription),
				keyPurchaseFrom:                      propStr(""),
				keyPurchaseDate:                      propStr("YYYY-MM-DD"),
				"purchaseTime":                       propStr("Deprecated alias for purchaseDate"),
				keyEstimatedMarketValue:              propNullableNum("Estimated used-market value for the whole record (null to clear; 0 sets zero)"),
				keyEstimatedMarketValueDate:          propStr("YYYY-MM-DD date the used-market value was determined (empty string to clear)"),
				keyEstimatedMarketValueJustification: propStr("Justification for the estimated used-market value (max 1000 chars)"),
				keyNotes:                             propStr(""),
				keyLifetimeWarranty:                  propBool(""),
				keyWarrantyDetails:                   propStr(""),
				keyWarrantyExpires:                   propStr("YYYY-MM-DD"),
				"notifyWarrantyExpiration":           propBool(""),
				"soldDate":                           propStr("YYYY-MM-DD"),
				"soldTo":                             propStr(""),
				keySoldPrice:                         propNum(""),
				keySoldPriceKnown:                    propBool(priceKnownDescription),
				"soldNotes":                          propStr(""),
				"garageSaleIncludes": map[string]any{"type": schemaTypeArray, keyItems: schemaObj(map[string]any{
					"id": propSafeID("Installation included in the sale"), "revision": propInt("Current installation revision", intPtr(1), nil),
				}, "id", "revision")},
				"garageSaleKeeps": map[string]any{"type": schemaTypeArray, keyItems: schemaObj(map[string]any{
					"partId": propSafeID("Registered component kept outside the sale"), "revision": propInt("Current component revision", intPtr(1), nil),
				}, "partId", "revision")},
				keyParentID:     propSafeID(""),
				keyLocationID:   propSafeID(""),
				keyEntityTypeID: propSafeID(""),
				keyTagIDs:       propStrArray("Tag UUIDs", 0),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if err := checkIfUpdatedAt(args, existing.UpdatedAt); err != nil {
					return nil, err
				}
				upd, err := existing.AsUpdate()
				if err != nil {
					return nil, err
				}
				clean := maps.Clone(args)
				delete(clean, keyIfUpdatedAt)
				if err := applyItemUpdate(clean, existing, &upd); err != nil {
					return nil, err
				}
				return updateVersionedItem(ctx, env, sc.GID, existing, upd)
			},
		},
		{
			Name:        "items_patch",
			Description: "Partially update an item's quantity, parent, location, entity type, tags, or archive status.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":                  propSafeID("Entity UUID"),
				keyQuantity:           propNum(""),
				keyParentID:           propSafeID(""),
				keyLocationID:         propSafeID(""),
				keyEntityTypeID:       propSafeID(""),
				keyTagIDs:             propStrArray("Tag UUIDs", 0),
				keyArchived:           propBool("Set the archived flag"),
				"confirmGarageResume": propBool("Confirm pending work was reviewed before returning a vehicle to Active"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				var patch repo.EntityPatch
				if err := decodeValid(args, &patch); err != nil {
					return nil, err
				}
				patch.ID = id
				if err := env.Repos.Entities.Patch(ctx, sc.GID, id, patch); err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
			},
		},
		{
			Name:        "items_delete",
			Description: "Delete an item or entity by UUID.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"id":                   propSafeID("Entity UUID"),
				keyDryRun:              propBool("Preview dependent history without deleting"),
				"confirmCableLinks":    propStr("Confirmation from the current cable deletion preview"),
				"confirmGarageHistory": propBool("Confirm permanent deletion after reviewing the Garage history"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if dryRun, _ := getBool(args, keyDryRun); dryRun {
					return env.Repos.Entities.DeletionPreview(ctx, sc.GID, id)
				}
				confirmed, _ := getBool(args, "confirmGarageHistory")
				token, _ := getString(args, "confirmCableLinks")
				if err := env.Repos.Entities.DeleteWithConfirmation(ctx, sc.GID, id, confirmed, token); err != nil {
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "items_duplicate",
			Description: "Duplicate an existing item by UUID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Entity UUID"),
				"copyMaintenance":  propBool(""),
				"copyAttachments":  propBool(""),
				"copyCustomFields": propBool(""),
				"copyPrefix":       propStr(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				var opts repo.DuplicateOptions
				if err := decodeInto(args, &opts); err != nil {
					return nil, err
				}
				return env.Services.Entities.Duplicate(sc, sc.GID, id, opts)
			},
		},
		{
			Name:        "items_custom_field_names",
			Description: "List all custom field names used in the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.Entities.GetAllCustomFieldNames(ctx, sc.GID)
			},
		},
		{
			Name:        "items_custom_field_values",
			Description: "List distinct values for a custom field name.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"name": propStr("Custom field name"),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				name, _ := getString(args, "name")
				if name == "" {
					return nil, fmt.Errorf("name is required")
				}
				return env.Repos.Entities.GetAllCustomFieldValues(ctx, sc.GID, name)
			},
		},
		{
			Name:        "items_maintenance_list",
			Description: "List maintenance entries for a specific item.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Repos.MaintEntry.GetMaintenanceByItemID(ctx, sc.GID, id, repo.MaintenanceFilters{})
			},
		},
		{
			Name:        "items_maintenance_create",
			Description: "Add a maintenance entry to an item.",
			Write:       true,
			StrictNulls: true,
			InputSchema: schemaObj(map[string]any{
				"id":                     propSafeID("Entity UUID"),
				"name":                   propStr(""),
				keyDescription:           propStr(""),
				"cost":                   propNum("Legacy amount in the collection currency"),
				maintenanceEstimatedCost: propNullableNum("Planned estimate in the collection currency"),
				maintenanceActualCost:    propNullableNum("Actual expense in the collection currency, including zero"),
				"scheduledDate":          propStr("YYYY-MM-DD"),
				maintenanceCompletedDate: propStr("YYYY-MM-DD"),
			}, "id", "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				// MaintenanceEntryCreate expects cost as a string (the REST
				// contract), while the tool takes a number.
				rest := maps.Clone(args)
				delete(rest, "cost")
				var in repo.MaintenanceEntryCreate
				if err := decodeValid(rest, &in); err != nil {
					return nil, err
				}
				in.Cost, _ = getFloat(args, "cost")
				if err := in.Validate(); err != nil {
					return nil, err
				}
				return env.Repos.MaintEntry.Create(ctx, sc.GID, id, in)
			},
		},
		{
			Name:        "items_maintenance_delete",
			Description: "Delete a maintenance entry by ID.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Maintenance entry UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				if err := env.Repos.MaintEntry.Delete(ctx, sc.GID, id); err != nil {
					if errors.Is(err, repo.ErrBookedMaintenance) || errors.Is(err, repo.ErrStructuredMaintenance) {
						return nil, NewStructuredError(errCodeConflict, err.Error())
					}
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": id.String()}, nil
			},
		},
		{
			Name:        "items_children_list",
			Description: "List related child items/accessories/components/packaging nested under a parent item or location.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Parent item or location UUID"),
				keyIncludeArchived: propBool("Include archived children (default false)"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				parentID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				includeArchived, _ := getBool(args, keyIncludeArchived)
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				if _, ok := byID[parentID]; !ok {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("entity %s not found", parentID))
				}
				children := make([]map[string]any, 0)
				for _, e := range entities {
					if e.Parent == nil || e.Parent.ID != parentID {
						continue
					}
					if !includeArchived && e.Archived {
						continue
					}
					children = append(children, formatEntityView(e, byID, "summary", nil))
				}
				return map[string]any{
					"parentId": parentID.String(),
					keyCount:   len(children),
					"children": children,
				}, nil
			},
		},
		{
			Name:        "items_split",
			Description: "Safely split a multi-quantity item into two records: decrements the original's quantity and creates a new record with splitQuantity. Whole-record monetary values (purchasePrice, estimatedMarketValue, soldPrice) are allocated proportionally by default so totals are never doubled. Attachment copying is explicit (default false).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID("Source item UUID"),
				"splitQuantity":    propNum("Positive quantity to split off (must be less than current quantity)"),
				"newName":          propStr("Optional name for the new split item"),
				keyParentID:        propSafeID("Optional parent location/item UUID for the new item"),
				keyLocationID:      propSafeID("Optional explicit location UUID for the new item"),
				keyNotes:           propStr("Optional notes for the new item"),
				"valueAllocation":  propEnum("How to allocate whole-record monetary totals (default proportional)", "proportional", "keep_on_source", "duplicate"),
				"copyAttachments":  propBool("Copy attachments to the split item (default false)"),
				"copyCustomFields": propBool("Copy custom fields to the split item (default true)"),
				"copyMaintenance":  propBool("Copy maintenance entries to the split item (default false)"),
				keyDryRun:          propBool("When true, preview split quantities without writing"),
				keyIfUpdatedAt:     propStr("Optional optimistic concurrency precondition (RFC3339)"),
			}, "id", "splitQuantity"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				splitQty, ok := getFloat(args, "splitQuantity")
				if !ok || splitQty <= 0 {
					return nil, NewStructuredError(errCodeValidation, "splitQuantity must be a positive number")
				}
				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if err := env.Repos.Entities.CheckCableIdentity(ctx, sc.GID, id); err != nil {
					return nil, err
				}
				hasHistory, err := env.Repos.Entities.HasGarageHistory(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				if hasHistory {
					return nil, repo.ErrGarageIdentity
				}

				if err := checkIfUpdatedAt(args, existing.UpdatedAt); err != nil {
					return nil, err
				}
				if splitQty >= existing.Quantity {
					return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("splitQuantity (%v) must be less than current quantity (%v)", splitQty, existing.Quantity))
				}

				// Validate destination parent/location BEFORE duplicating so a bad destination never leaves an orphan copy.
				var targetParentID, targetLocID uuid.UUID
				hasParent := false
				hasLoc := false
				if _, hasP := getString(args, keyParentID); hasP {
					pid, err := requireUUID(args, keyParentID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if _, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, pid); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("parentId %s not found in current group", pid))
					}
					targetParentID = pid
					hasParent = true
				}
				if _, hasL := getString(args, keyLocationID); hasL {
					lid, err := requireUUID(args, keyLocationID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if _, err := requireLocation(ctx, env, sc.GID, lid); err != nil {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("locationId %s is not a valid location in current group", lid))
					}
					targetLocID = lid
					hasLoc = true
				}

				valueAlloc, _ := getString(args, "valueAllocation")
				if valueAlloc == "" {
					valueAlloc = "proportional"
				}
				remQty := existing.Quantity - splitQty
				ratio := splitQty / existing.Quantity

				round2 := func(v float64) float64 {
					return math.Round(v*100) / 100
				}
				allocMoney := func(total float64) (srcVal, splitVal float64) {
					switch valueAlloc {
					case "keep_on_source":
						return total, 0
					case "duplicate":
						return total, total
					default:
						sv := round2(total * ratio)
						return round2(total - sv), sv
					}
				}
				srcPurchase, splitPurchase := allocMoney(existing.PurchasePrice)
				srcSold, splitSold := allocMoney(existing.SoldPrice)
				var srcEMV, splitEMV *float64
				if existing.EstimatedMarketValue != nil {
					a, b := allocMoney(*existing.EstimatedMarketValue)
					srcEMV = &a
					splitEMV = &b
				}

				dryRun, _ := getBool(args, keyDryRun)
				if dryRun {
					return map[string]any{
						keyDryRun:             true,
						"sourceId":            existing.ID.String(),
						"remainingQuantity":   remQty,
						"splitQuantity":       splitQty,
						"valueAllocation":     valueAlloc,
						"sourcePurchasePrice": srcPurchase,
						"splitPurchasePrice":  splitPurchase,
						"sourceMarketValue":   srcEMV,
						"splitMarketValue":    splitEMV,
						"sourceSoldPrice":     srcSold,
						"splitSoldPrice":      splitSold,
					}, nil
				}
				copyAtt, _ := getBool(args, "copyAttachments")
				copyFields := true
				if b, ok := getBool(args, "copyCustomFields"); ok {
					copyFields = b
				}
				copyMaint, _ := getBool(args, "copyMaintenance")

				// Pre-validate update payloads before creating the duplicate.
				srcUpd, err := existing.AsUpdate()
				if err != nil {
					return nil, err
				}
				srcUpd.Quantity = remQty
				srcUpd.PurchasePrice = srcPurchase
				srcUpd.EstimatedMarketValue = srcEMV
				srcUpd.SoldPrice = srcSold
				if err := validate.Check(srcUpd); err != nil {
					return nil, err
				}

				updatedSrc, created, err := env.Services.Entities.SplitByGroup(ctx, sc.GID, srcUpd, existing.UpdatedAt, repo.DuplicateOptions{
					CopyAttachments:  copyAtt,
					CopyCustomFields: copyFields,
					CopyMaintenance:  copyMaint,
				}, func(created repo.EntityOut, newUpd *repo.EntityUpdate) error {
					newUpd.Quantity = splitQty
					newUpd.PurchasePrice = splitPurchase
					newUpd.EstimatedMarketValue = splitEMV
					newUpd.SoldPrice = splitSold
					if nn, ok := getString(args, "newName"); ok && strings.TrimSpace(nn) != "" {
						newUpd.Name = strings.TrimSpace(nn)
					} else {
						newUpd.Name = existing.Name
					}
					if hasParent || hasLoc {
						moveArgs := map[string]any{}
						if hasParent {
							moveArgs[keyParentID] = targetParentID.String()
						}
						if hasLoc {
							moveArgs[keyLocationID] = targetLocID.String()
						}
						if err := applyItemUpdate(moveArgs, created, newUpd); err != nil {
							return err
						}
					}
					if n, ok := getString(args, keyNotes); ok {
						newUpd.Notes = n
					}
					return validate.Check(*newUpd)
				})
				if err != nil {
					return nil, versionConflict(err)
				}
				return map[string]any{
					keyDryRun:         false,
					"valueAllocation": valueAlloc,
					"source":          updatedSrc,
					"splitRecord":     created,
				}, nil
			},
		},
		{
			Name:        "items_merge",
			Description: "Safely merge a source item into a target item with explicit quantity, tag, custom field, attachment, child, and source-disposition controls. Deleting the source requires sourceDisposition='delete' AND confirmDeleteSource=true.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"sourceId":            propSafeID("Source item UUID to merge from"),
				"targetId":            propSafeID("Target item UUID to merge into"),
				"combineQuantity":     propBool("Add source quantity to target quantity (default true)"),
				"combineValues":       propBool("Add whole-record monetary totals (purchasePrice, estimatedMarketValue, soldPrice) when merging. Defaults to true when combineQuantity is true and sourceDisposition is archive or delete."),
				"attachmentMode":      propEnum("How to handle source attachments (default skip)", "skip", "copy", "move"),
				"mergeCustomFields":   propEnum("How to merge custom fields (default keep_target)", "keep_target", "prefer_source", "skip"),
				"moveChildren":        propBool("Reparent source's child items under target (default true)"),
				"sourceDisposition":   propEnum("What to do with source after merge (default archive)", "keep", "archive", "delete"),
				"confirmDeleteSource": propBool("Required true when sourceDisposition is 'delete'"),
				keyDryRun:             propBool("When true, preview merge plan without modifying records"),
			}, "sourceId", "targetId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				sourceID, err := requireUUID(args, "sourceId")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				targetID, err := requireUUID(args, "targetId")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if sourceID == targetID {
					return nil, NewStructuredError(errCodeValidation, "sourceId and targetId must be different")
				}
				disposition, _ := getString(args, "sourceDisposition")
				if disposition == "" {
					disposition = attachmentArchiveAction
				}
				confirmDel, _ := getBool(args, "confirmDeleteSource")
				if disposition == "delete" && !confirmDel {
					return nil, NewStructuredError(errCodeValidation, "sourceDisposition='delete' requires confirmDeleteSource=true")
				}
				dryRun, _ := getBool(args, keyDryRun)
				combineQty := true
				if b, ok := getBool(args, "combineQuantity"); ok {
					combineQty = b
				}
				attMode, _ := getString(args, "attachmentMode")
				if attMode == "" {
					attMode = "skip"
				}
				fieldMode, _ := getString(args, "mergeCustomFields")
				if fieldMode == "" {
					fieldMode = "keep_target"
				}
				moveChildren := true
				if b, ok := getBool(args, "moveChildren"); ok {
					moveChildren = b
				}

				combineValues := combineQty && disposition != "keep"
				if b, ok := getBool(args, "combineValues"); ok {
					combineValues = b
				}
				merge, err := env.Repos.Entities.Merge(ctx, sc.GID, repo.EntityMerge{
					SourceID: sourceID, TargetID: targetID,
					DryRun: dryRun, CombineQuantity: combineQty, CombineValues: combineValues,
					AttachmentMode: attMode, FieldMode: fieldMode, MoveChildren: moveChildren,
					SourceDisposition: disposition, MaxAttachmentBytes: env.maxUploadBytes(), Currencies: env.Services.Currencies,
				})
				if err != nil {
					return nil, err
				}
				if dryRun {
					return merge.Preview, nil
				}
				return map[string]any{
					keyDryRun: false, "target": merge.Target, "sourceId": sourceID.String(),
					"sourceDisposition": disposition, "copiedAttachments": merge.CopiedAttachments,
					"movedChildren": merge.MovedChildren,
				}, nil
			},
		},
	}
}

// validateCreateItemWithFullArgs validates both EntityCreate fields and any
// extended fields (serial, purchase, warranty, valuation, sold, etc.) before
// inserting into the database. Reused by items_batch_create dry runs.
func validateCreateItemWithFullArgs(args map[string]any) (repo.EntityCreate, bool, error) {
	var in repo.EntityCreate
	in.Quantity = 1
	if err := decodeValid(args, &in); err != nil {
		return repo.EntityCreate{}, false, err
	}
	if ref, ok := getString(args, "importRef"); ok && strings.TrimSpace(ref) != "" {
		in.ImportRef = strings.TrimSpace(ref)
	}
	extendedKeys := []string{
		keySerialNumber, keyPurchasePrice, keyPurchasePriceKnown, keyPurchaseFrom, keyPurchaseDate,
		keyEstimatedMarketValue, keyEstimatedMarketValueDate, keyEstimatedMarketValueJustification,
		keyNotes, keyInsured, keyArchived, keyLifetimeWarranty, keyWarrantyDetails, keyWarrantyExpires,
		"notifyWarrantyExpiration", "soldDate", "soldTo", keySoldPrice, keySoldPriceKnown, "soldNotes",
	}
	needsUpdate := false
	for _, k := range extendedKeys {
		if _, has := args[k]; has {
			needsUpdate = true
			break
		}
	}
	if needsUpdate {
		dummy := repo.EntityOut{EntitySummary: repo.EntitySummary{Name: in.Name, Quantity: in.Quantity}}
		preUpd := repo.EntityUpdate{Name: in.Name, Quantity: in.Quantity}
		if err := applyItemUpdate(args, dummy, &preUpd); err != nil {
			return repo.EntityCreate{}, false, err
		}
	}
	return in, needsUpdate, nil
}

func createItemWithFullArgs(sc services.Context, env *Env, args map[string]any) (repo.EntityOut, bool, error) {
	in, needsUpdate, err := validateCreateItemWithFullArgs(args)
	if err != nil {
		return repo.EntityOut{}, false, NewStructuredError(errCodeValidation, err.Error())
	}
	var extend func(repo.EntityOut, *repo.EntityUpdate) error
	if needsUpdate {
		extend = func(created repo.EntityOut, update *repo.EntityUpdate) error {
			return applyItemUpdate(args, created, update)
		}
	}
	out, replayed, err := env.Services.Entities.CreateImportedItem(sc, in, extend)
	return out, replayed, itemCreateError(err, in.ImportRef)
}

func itemCreateError(err error, ref string) error {
	switch {
	case errors.Is(err, repo.ErrAmbiguousImportRef), ent.IsNotSingular(err):
		return NewStructuredError(errCodeConflict, repo.ErrAmbiguousImportRef.Error(), map[string]any{"importRef": ref})
	case data.IsContention(err):
		message := "Inventory is busy. Retry this item creation after a short delay."
		if ref != "" {
			message = "Inventory is busy. Retry this item creation with the same importRef."
		}
		return &StructuredError{Code: errCodeBusy, Message: message, RetryAfterSeconds: 1}
	default:
		return err
	}
}

// applyItemUpdate overlays the supplied arguments on upd.
func applyItemUpdate(args map[string]any, existing repo.EntityOut, upd *repo.EntityUpdate) error {
	args = maps.Clone(args)
	if alias, ok := args["purchaseTime"]; ok {
		if _, set := args[keyPurchaseDate]; !set {
			args[keyPurchaseDate] = alias
		}
	}
	// Decoding into a populated slice would merge old elements into new ones.
	if _, ok := args["fields"]; ok {
		upd.Fields = nil
	}

	oldParent := upd.ParentID
	if err := decodeInto(args, upd); err != nil {
		return err
	}
	upd.ID = existing.ID
	upd.SetPurchasePriceKnown = getBoolPtr(args, keyPurchasePriceKnown)
	upd.SetSoldPriceKnown = getBoolPtr(args, keySoldPriceKnown)
	if known := upd.SetSoldPriceKnown; known != nil && existing.DispositionRecorded && *known != existing.SoldPriceKnown {
		return repo.ErrDispositionConflict
	}

	_, hasParent := args[keyParentID]
	_, hasLocation := args[keyLocationID]
	switch {
	case hasParent && !hasLocation && upd.ParentID != oldParent:
		// A move takes the item with it; an old override would keep it behind.
		upd.LocationID = uuid.Nil
	case hasLocation && !hasParent:
		// An item sitting directly in a location moves to the new one. Inside
		// another item, the location stays an override.
		if p := existing.Parent; p != nil && p.EntityType != nil && p.EntityType.IsLocation {
			upd.ParentID = uuid.Nil
		}
	}

	return validate.Check(upd)
}
