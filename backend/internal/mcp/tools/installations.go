package tools

import (
	"context"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func installationTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_installation_history", Description: "List fittings and removals for a host or physical component, including earlier hosts and undone fitments.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Homebox item UUID"), serviceCursor: propSafeID("Next installation cursor"),
				usageLimit: propInt("Page size", intPtr(1), intPtr(100))}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.Installations(auth, item, cursor, limit)
			},
		},
		{
			Name: "vehicles_component_locations", Description: "List registered parts, spares, removed originals, keys and accessories with physical inventory locations and current installation hosts.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Homebox item UUID"), serviceCursor: propSafeID("Next component cursor"),
				usageLimit: propInt("Page size", intPtr(1), intPtr(100))}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.Components(auth, item, cursor, limit)
			},
		},
		{
			Name: "vehicles_component_usage", Description: "Read confirmed mounted usage and gaps for a physical part. Prior usage is returned separately when recorded.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Physical component UUID"),
				"dimension": propEnum("Usage dimension", "distance", "duration", "cycles", "volume"),
				"unit":      propStr("Display unit"), "measure": propStr("Exact meter name, if needed to disambiguate")}, "id", "dimension", "unit"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				dimension, _ := args["dimension"].(string)
				measure, _ := args["measure"].(string)
				unit, _ := args["unit"].(string)
				return env.Services.Garage.ComponentUsage(auth, item, garage.Dimension(dimension), measure, unit, time.Now())
			},
		},
		{
			Name: "vehicles_component_service_history", Description: "Read operations explicitly recorded against a physical component across hosts. Visit and invoice costs stay on the service visit.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Physical component UUID"), serviceCursor: propSafeID("Next operation cursor"),
				usageLimit: propInt("Page size", intPtr(1), intPtr(100))}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ComponentWork(auth, item, cursor, limit)
			},
		},
		{
			Name: "vehicles_change_installations", Write: true,
			Description: "Preview or record fittings, removals, transfers, replacements, and corrections. Undo records an inverse and retains the original history.",
			InputSchema: garagePreviewWriteSchema(map[string]any{"command": installationCommandSchema(), "preview": propBool("Validate without saving")}, "command", "command"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				command, err := decodeUsagePayload[repo.InstallationCommandInput](args, "command")
				if err != nil {
					return nil, err
				}
				preview, _ := args["preview"].(bool)
				return env.Services.Garage.ChangeInstallations(auth, command, preview, time.Now())
			},
		},
	}
}

func installationCommandSchema() map[string]any {
	point := schemaObj(map[string]any{"date": propStr("Local event date in YYYY-MM-DD"), "time": propStr("Optional local time in HH:MM"),
		serviceDayOrder: propInt("Same-day installation order", intPtr(1), intPtr(1000000))}, "date", serviceDayOrder)
	reading := schemaObj(map[string]any{"meterId": propSafeID("Meter UUID"), "readingId": propSafeID("Confirmed reading UUID")}, "meterId", "readingId")
	readings := map[string]any{"type": schemaTypeArray, keyItems: reading, keyMaxItems: 25}
	change := schemaObj(map[string]any{
		"kind": propEnum("Change kind", "fit", "remove", "transfer", "correct"), "partId": propSafeID("Physical part UUID"),
		"installationId": propSafeID("Current installation UUID"), serviceExpectedRevision: propInt("Current revision", intPtr(0), nil),
		"hostId": propSafeID("Destination host UUID"), serviceRoleID: propSafeID("Destination equipment role UUID"), "adapterId": propSafeID("Adapter item UUID"),
		"at": point, "end": point, "observed": propBool("First confirmed fitted on this day with installation date unknown"),
		"removalReadings": readings, "fitReadings": readings,
		"removalLineId": propSafeID("Removal operation line UUID"), "fitLineId": propSafeID("Fit operation line UUID"),
	}, "kind", "partId", "at")
	return schemaObj(map[string]any{"requestKey": propStr("Unique retry key; required unless preview is true"), "reason": propStr("Correction or undo reason"),
		"changes": map[string]any{"type": schemaTypeArray, keyItems: change, keyMaxItems: 25}, "undoOfId": propSafeID("Action UUID to undo")})
}
