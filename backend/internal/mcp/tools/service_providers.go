package tools

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func providerToolError(err error) error {
	if errors.Is(err, repo.ErrGarageRequestConflict) || errors.Is(err, repo.ErrServiceInvoice) || errors.Is(err, repo.ErrServiceReconciled) {
		return NewStructuredError(errCodeConflict, err.Error())
	}
	return garageImportError(err)
}

func serviceProviderTools(env *Env) []ToolDef {
	providerSettings := schemaObj(map[string]any{
		"name":                  propStr("Provider or workshop name; required when creating"),
		"contact":               propStr("Contact details; omit to preserve, empty to clear"),
		wheelLocation:           propStr("Location; omit to preserve, empty to clear"),
		keyNotes:                propStr("Notes; omit to preserve, empty to clear"),
		"diy":                   propBool("DIY provider; omit to preserve"),
		"retired":               propBool("Retired provider; omit to preserve"),
		serviceRequestKey:       propStr("Stable retry key; reuse only for the same request"),
		serviceExpectedRevision: propInt("Zero to create or reuse; current revision to edit", intPtr(0), nil),
	}, serviceRequestKey, serviceExpectedRevision)
	providerSettings[schemaKeyAdditionalProperties] = false
	linkSettings := schemaObj(map[string]any{
		"providerId":            propNullableID("Existing active provider UUID, or explicit null to clear"),
		serviceRequestKey:       propStr("Stable retry key; reuse only for the same request"),
		serviceExpectedRevision: propInt("Current service record revision", intPtr(1), nil),
	}, "providerId", serviceRequestKey, serviceExpectedRevision)
	linkSettings[schemaKeyAdditionalProperties] = false
	return []ToolDef{
		{
			Name:        "vehicles_service_providers_list",
			Description: "List or search collection-local Garage service providers by name or location. Retired providers are excluded by default; use includeRetired to inspect them. Contact details are private to authenticated users.",
			InputSchema: schemaObj(map[string]any{
				"search":         propStr("Optional name or location substring"),
				"includeRetired": propBool("Include retired entries"),
				"offset":         propInt("Offset from nextOffset", intPtr(0), intPtr(1000000)),
				usageLimit:       propInt("Page size (1–100)", intPtr(1), intPtr(100)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				search, _ := getString(args, "search")
				retired, _ := getBool(args, "includeRetired")
				offset, _ := getInt(args, "offset")
				limit, _ := getInt(args, usageLimit)
				out, err := env.Services.Garage.SearchServiceProviders(sc, search, retired, offset, limit)
				return out, providerToolError(err)
			},
		},
		{
			Name:        "vehicles_service_provider_get",
			Description: "Read one Garage service provider by its collection-local UUID, including current revision and contact details.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Provider UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.ServiceProvider(sc, id)
				return out, providerToolError(err)
			},
		},
		{
			Name: "vehicles_service_provider_save", Write: true,
			Annotations: &ToolAnnotations{Idempotent: true},
			Description: "Create or reuse an active provider by unique normalized exact name, or edit a provider by ID and current revision. If a matching name has conflicting details, is retired, or is ambiguous, review the directory before editing. Omitted edit fields stay unchanged; no implicit merge or unretire.",
			InputSchema: schemaObj(map[string]any{
				scheduleRecordArg: propSafeID("Existing provider UUID when editing"),
				schedulePayload:   providerSettings,
			}, schedulePayload),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := optionalUsageID(args, scheduleRecordArg)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.ProviderPatch](args, schedulePayload)
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.SaveProviderPatch(sc, id, in, time.Now())
				return out, providerToolError(err)
			},
		},
		{
			Name: "vehicles_service_provider_set", Write: true,
			Annotations: &ToolAnnotations{Idempotent: true},
			Description: "Set or clear only the provider on an existing standalone completed visit or unreconciled historical service record. Requires exact item and record UUID, revision and retry key. All service lines, evidence, dates, readings, costs and provenance stay unchanged. Shared invoices and reconciled history must use their corresponding editors.",
			InputSchema: schemaObj(map[string]any{
				"id":              propSafeID("Vehicle item UUID"),
				scheduleRecordArg: propSafeID("Service record UUID"),
				"kind":            propEnum("Service record kind", "visit", "historical"),
				schedulePayload:   linkSettings,
			}, "id", scheduleRecordArg, "kind", schedulePayload),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				if record == uuid.Nil {
					return nil, NewStructuredError(errCodeValidation, "service record UUID is required")
				}
				kind, _ := getString(args, "kind")
				payload, _ := args[schedulePayload].(map[string]any)
				if _, ok := payload["providerId"]; !ok {
					return nil, NewStructuredError(errCodeValidation, "providerId is required; use explicit null to clear")
				}
				in, err := decodeUsagePayload[repo.ServiceProviderLink](args, schedulePayload)
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.SetServiceProvider(sc, item, record, kind, in, time.Now())
				return out, providerToolError(err)
			},
		},
	}
}
