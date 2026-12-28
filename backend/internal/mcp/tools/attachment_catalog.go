package tools

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	attachmentArchiveAction = "archive"
	fieldsKey               = "fields"
	attachmentPrimaryKey    = "primary"
	attachmentFilenameKey   = "filename"
	attachmentRevisionKey   = "revision"
)

func attachmentObjectList() map[string]any {
	return map[string]any{"type": schemaTypeArray, keyItems: schemaObj(nil)}
}

func attachmentCategoryOutput() map[string]any {
	return schemaObj(map[string]any{
		"id": propStr("Category key"), "name": propStr("Category name"), "group": propStr("Catalog group"),
		"label": propStr("Built-in selector label"), "heading": propStr("Built-in section heading"),
		"archived": propBool("Whether assignments are disabled"), attachmentRevisionKey: propInt("Current revision", nil, nil),
	}, "id", "group")
}

func attachmentToolError(err error) error {
	if err == nil {
		return nil
	}
	var conflict *repo.AttachmentConflict
	switch {
	case errors.As(err, &conflict):
		return NewStructuredError(errCodeConflict, err.Error(), map[string]any{"id": conflict.ID, "currentRevision": conflict.Revision, fieldsKey: conflict.Fields})
	case errors.Is(err, repo.ErrInvalidAttachmentType), errors.Is(err, repo.ErrInvalidAttachmentDetails):
		return NewStructuredError(errCodeValidation, err.Error())
	case errors.Is(err, repo.ErrAttachmentRetry):
		return NewStructuredError("retryable", err.Error())
	case errors.Is(err, repo.ErrAttachmentReceiptUnavailable), errors.Is(err, repo.ErrAttachmentReferenced):
		return NewStructuredError(errCodeConflict, err.Error())
	case ent.IsNotFound(err), errors.Is(err, repo.ErrInvalidAttachmentReference):
		return NewStructuredError(errCodeNotFound, "attachment or category is unavailable")
	default:
		return err
	}
}

func decodeAttachmentToolArgs(args map[string]any, out any) error {
	data, err := json.Marshal(args)
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		return NewStructuredError(errCodeValidation, err.Error())
	}
	return nil
}

func attachmentEditProperties() map[string]any {
	return map[string]any{
		issueTitleField:      propNullableStr("Display title; null clears to the original filename"),
		"type":               propEnum("Built-in category", attachmentTypeValues...),
		"customCategoryId":   propNullableID("Custom category UUID; null clears the assignment"),
		attachmentPrimaryKey: propBool("Primary photo status"),
		keyDescription:       propNullableStr("Plain text description"),
		"date":               propNullableStr("Calendar date YYYY-MM-DD"),
		"dateKind":           propNullableStr("Date kind"),
		"version":            propNullableStr("Vendor version text"),
		"metadata":           map[string]any{"type": []string{schemaTypeObject, "null"}, keyDescription: "Typed attachment profile values; null fields clear"},
		"targets":            map[string]any{"type": []string{schemaTypeArray, "null"}, "maxItems": 64, keyItems: map[string]any{"type": schemaTypeObject}},
		"expectedRevision":   propInt("Current attachment revision", intPtr(1), nil),
	}
}

//nolint:gocyclo // Register related catalog, search, and preferences tools with their authorization checks.
func attachmentCatalogTools(env *Env) []ToolDef {
	read := &ToolAnnotations{ReadOnly: true, Idempotent: true}
	defs := []ToolDef{
		{
			OutputSchema: schemaObj(map[string]any{"builtins": attachmentObjectList(), "custom": attachmentObjectList(), "canManage": propBool("Whether the caller can manage categories"),
				"groups": propStrArray("Category groups", 0), "profiles": attachmentObjectList(),
				"platforms": propStrArray("Hardware platforms", 0), "operatingSystems": propStrArray("Operating systems", 0),
				"architectures": propStrArray("Processor architectures", 0), "dateKinds": propStrArray("Attachment date kinds", 0)}, "builtins", "custom", "canManage"),
			Name: "attachment_categories_list", Description: "List attachment categories, groups, and metadata field definitions.", Annotations: read,
			InputSchema: schemaObj(map[string]any{"archived": propBool("Include archived custom categories")}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				archived, _ := getBool(args, "archived")
				custom, err := env.Repos.Attachments.Categories(ctx, sc.GID, archived)
				if err != nil {
					return nil, attachmentToolError(err)
				}
				canManage := false
				if !services.IsWorkloadIdentityAuth(ctx) && sc.UID != uuid.Nil {
					canManage, err = env.Repos.Groups.IsOwnerOf(ctx, sc.UID, sc.GID)
					if err != nil {
						return nil, err
					}
				}
				return map[string]any{"canManage": canManage, "builtins": attachmentcatalog.List(), "groups": attachmentcatalog.Groups, "custom": repo.ViewAttachmentCategories(custom),
					"profiles": attachmentcatalog.Profiles, "platforms": attachmentcatalog.Platforms, "operatingSystems": attachmentcatalog.OperatingSystems,
					"architectures": attachmentcatalog.Architectures, "dateKinds": attachmentcatalog.DateKinds}, attachmentToolError(err)
			},
		},
		{
			OutputSchema: attachmentCategoryOutput(),
			Name:         "attachment_categories_get", Description: "Read a built-in category or a custom category in the active collection.", Annotations: read,
			InputSchema: schemaObj(map[string]any{"id": propStr("Built-in key or custom UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				key, _ := getString(args, "id")
				if category, ok := attachmentcatalog.Get(key); ok {
					return category, nil
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				result, err := env.Repos.Attachments.Category(ctx, sc.GID, id)
				return repo.ViewAttachmentCategory(result), attachmentToolError(err)
			},
		},
		{
			OutputSchema: schemaObj(map[string]any{"suggestions": map[string]any{"type": schemaTypeArray, keyItems: attachmentObjectList()}}, "suggestions"),
			Name:         "attachment_categories_suggest", Description: "Rank categories from file names, MIME hints and optional authorized item context.", Annotations: read,
			InputSchema: schemaObj(map[string]any{"files": map[string]any{"type": schemaTypeArray, "minItems": 1, "maxItems": 64, keyItems: schemaObj(map[string]any{
				attachmentFilenameKey: propStr("Original filename"), "mimeType": propStr("Declared MIME type"), "entityId": propSafeID("Optional item or location UUID"),
			})}}, "files"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var input struct {
					Files []repo.AttachmentSuggestionInput `json:"files"`
				}
				if err := decodeAttachmentToolArgs(args, &input); err != nil {
					return nil, err
				}
				if len(input.Files) == 0 || len(input.Files) > 64 {
					return nil, NewStructuredError(errCodeValidation, "provide between one and 64 files")
				}
				userID := sc.UID
				scopes, delegated := oauth.GrantScopesFromContext(ctx)
				if services.IsWorkloadIdentityAuth(ctx) || (delegated && !oauth.ScopeAllows(scopes, oauth.ScopeAccountRead)) {
					userID = uuid.Nil
				}
				out := make([][]repo.AttachmentSuggestion, 0, len(input.Files))
				for _, file := range input.Files {
					rows, err := env.Repos.Attachments.Suggest(ctx, sc.GID, userID, file)
					if err != nil {
						return nil, attachmentToolError(err)
					}
					out = append(out, rows)
				}
				return map[string]any{"suggestions": out}, nil
			},
		},
		{
			OutputSchema: schemaObj(map[string]any{keyItems: attachmentObjectList(), "total": propInt("Matching attachments", nil, nil), "categories": schemaObj(nil)}, keyItems, "total", "categories"),
			Name:         "attachments_search", Description: "Filter authorized collection attachments and return matching IDs and category counts.", Annotations: read,
			InputSchema: schemaObj(map[string]any{"entityId": propSafeID("Optional item or location UUID"), "query": propStr("Search title, filename or description"), "category": propStr("Built-in key or custom UUID"),
				keyDescription: propStr("Description substring"), "dateFrom": propStr("Earliest date YYYY-MM-DD"), "dateTo": propStr("Latest date YYYY-MM-DD"),
				"version": propStr("Version"), "vendor": propStr("Vendor"), "platform": propStr("Platform"), "os": propStr("OS family"),
				"osVersion": propStr("Exact normalized OS version"), "architecture": propStr("Architecture"), "offset": propInt("Results to skip", intPtr(0), nil),
				usageLimit: propInt("Maximum results", intPtr(1), intPtr(100))}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var filter repo.AttachmentSearch
				if err := decodeAttachmentToolArgs(args, &filter); err != nil {
					return nil, err
				}
				var entityID uuid.UUID
				if raw, ok := getString(args, "entityId"); ok {
					entityID, err = uuid.Parse(raw)
					if err != nil || entityID == uuid.Nil {
						return nil, NewStructuredError(errCodeValidation, "invalid entityId")
					}
				}
				result, err := env.Repos.Attachments.Search(ctx, sc.GID, entityID, filter)
				return result, attachmentToolError(err)
			},
		},
	}
	for _, operation := range []string{"create", "update", attachmentArchiveAction, "restore"} {
		properties := map[string]any{"name": propStr("Custom category name"), "group": propEnum("Catalog group", attachmentcatalog.Groups...)}
		required := []string{"name", "group"}
		if operation != "create" {
			properties["id"] = propSafeID("Custom category UUID")
			properties["expectedRevision"] = propInt("Current category revision", intPtr(1), nil)
			required = []string{"id", "expectedRevision"}
		}
		if operation == attachmentArchiveAction || operation == "restore" {
			delete(properties, "name")
			delete(properties, "group")
		}
		defs = append(defs, ToolDef{
			OutputSchema: attachmentCategoryOutput(),
			Name:         "attachment_categories_" + operation, Description: "Manage a collection custom attachment category.", Write: true,
			InputSchema: schemaObj(properties, required...),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := requireGroupOwner(ctx, env)
				if err != nil {
					return nil, err
				}
				var edit repo.AttachmentCategoryEdit
				if err := decodeAttachmentToolArgs(args, &edit); err != nil {
					return nil, err
				}
				id := uuid.Nil
				if operation != "create" {
					id, err = requireUUID(args, "id")
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
				}
				if operation == attachmentArchiveAction || operation == "restore" {
					if edit.Name != nil || edit.Group != nil {
						return nil, attachmentToolError(repo.ErrInvalidAttachmentDetails)
					}
					archive := operation == attachmentArchiveAction
					edit.Archived = &archive
				}
				result, err := env.Repos.Attachments.EditCategory(ctx, sc.GID, id, edit)
				return repo.ViewAttachmentCategory(result), attachmentToolError(err)
			},
		})
	}
	for _, operation := range []string{"get", "set", "reset"} {
		properties := map[string]any{}
		var required []string
		if operation != "get" {
			properties[attachmentRevisionKey] = propInt("Current preference revision", intPtr(0), nil)
			required = []string{attachmentRevisionKey}
		}
		if operation == "set" {
			properties["favorites"] = propStrArray("Ordered favorite category IDs", 1024)
			properties["hidden"] = propStrArray("Hidden category IDs", 1024)
			required = append(required, "favorites", "hidden")
		}
		defs = append(defs, ToolDef{
			OutputSchema: schemaObj(map[string]any{
				"favorites": propStrArray("Ordered favorite category IDs", 1024), "hidden": propStrArray("Hidden category IDs", 1024),
				attachmentRevisionKey: propInt("Current preference revision", nil, nil),
			}, "favorites", "hidden", attachmentRevisionKey),
			Name: "attachment_preferences_" + operation, Description: "Manage your own attachment picker preferences for the active collection.", Write: operation != "get",
			InputSchema: schemaObj(properties, required...),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := denyWorkloadIdentity(ctx)
				if err != nil {
					return nil, err
				}
				if operation == "get" {
					result, err := env.Repos.Attachments.Preferences(ctx, sc.GID, sc.UID)
					return result, attachmentToolError(err)
				}
				var pref repo.AttachmentPreferences
				if err := decodeAttachmentToolArgs(args, &pref); err != nil {
					return nil, err
				}
				if operation == "reset" {
					pref.Favorites, pref.Hidden = nil, nil
				}
				result, err := env.Repos.Attachments.SetPreferences(ctx, sc.GID, sc.UID, pref)
				return result, attachmentToolError(err)
			},
		})
	}
	return defs
}
