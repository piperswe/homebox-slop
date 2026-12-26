package tools

import (
	"context"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func ownershipTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_ownership_costs", Description: "Report costs for one scoped item or the collection's Garage vehicles. Includes separate currencies, annual costs, missing amounts and item ownership estimates.",
			InputSchema: schemaObj(map[string]any{
				"id":   propSafeID("Homebox item UUID. Omit for the collection report."),
				"from": propStr("Inclusive local date in YYYY-MM-DD"), "to": propStr("Inclusive local date in YYYY-MM-DD"),
				"year":     propInt("Calendar year. Omit when using dates.", intPtr(100), intPtr(9999)),
				"category": propEnum("Optional cost category", "maintenance", "repair", "modification", "consumables", "registration", "fuel", "charging", "other", "legacy_maintenance"),
				"offset":   propInt("Next event offset as returned by the report", intPtr(0), nil),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				item, err := optionalUsageID(args, "id")
				if err != nil {
					return nil, err
				}
				from, _ := getString(args, "from")
				to, _ := getString(args, "to")
				category, _ := getString(args, "category")
				year, _ := getInt(args, "year")
				offset, _ := getInt(args, "offset")
				return env.Services.Garage.OwnershipCosts(sc, item, repo.OwnershipFilter{From: from, To: to,
					Category: garage.CostCategory(category), Year: year, Offset: offset}, time.Now())
			},
		},
		{
			Name: "vehicles_export_service_history", Description: "Preview a redacted buyer history. Pass the preview token with the same selection to receive printable HTML privately. Optional identity, readings, build history, provenance and retained parts.",
			InputSchema: schemaObj(map[string]any{
				"id":   propSafeID("Homebox item UUID"),
				"from": propStr("Inclusive local date in YYYY-MM-DD"), "to": propStr("Inclusive local date in YYYY-MM-DD"),
				"identity": propBool("Include the make, model and year"), "reading": propBool("Include documented readings"),
				"build": propBool("Include build history"), "provenance": propBool("Include the recorded provenance"),
				"retainedParts": propBool("Include retained parts"), "previewToken": propStr("Confirmed preview token for printable HTML"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				from, _ := getString(args, "from")
				to, _ := getString(args, "to")
				identity, _ := getBool(args, "identity")
				reading, _ := getBool(args, "reading")
				build, _ := getBool(args, "build")
				provenance, _ := getBool(args, "provenance")
				retained, _ := getBool(args, "retainedParts")
				fields := garage.BuyerHistorySelection{CostPeriod: garage.CostPeriod{From: from, To: to}, Identity: identity,
					Reading: reading, Build: build, Provenance: provenance, RetainedParts: retained}
				token, _ := getString(args, "previewToken")
				if token == "" {
					return env.Services.Garage.GarageBuyerHistory(sc, item, fields, time.Now())
				}
				data, name, mediaType, err := env.Services.Garage.GarageBuyerExport(sc, item, services.GarageBuyerDownload{
					BuyerHistorySelection: fields, PreviewToken: token,
				}, time.Now())
				if err != nil {
					return nil, err
				}
				return map[string]any{"filename": name, "contentType": mediaType, "html": string(data)}, nil
			},
		},
	}
}
