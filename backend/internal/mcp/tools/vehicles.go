package tools

import (
	"context"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func vehicleTools(env *Env) []ToolDef {
	return append(vehicleImportProfileTools(env), []ToolDef{
		{
			Name:        "vehicles_list",
			Description: "List the current collection's Garage vehicles without identifiers. Includes former and archived vehicles unless filtered.",
			InputSchema: schemaObj(map[string]any{
				"lifecycle": propStr("Filter by active, former, or archived"),
				"kind":      propStr("Filter by vehicle kind key"),
				"query":     propStr("Search item name, make or model"),
				"cursor":    propSafeID("Next cursor from the preceding page"),
				"limit":     propInt("Page size (default 30)", intPtr(1), intPtr(100)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				kind, _ := getString(args, "kind")
				lifecycle, _ := getString(args, "lifecycle")
				search, _ := getString(args, "query")
				limit, _ := getInt(args, "limit")
				q := repo.VehicleQuery{Kind: kind, Lifecycle: garage.Lifecycle(lifecycle), Search: search, Limit: limit}
				if _, ok := args["cursor"]; ok {
					q.Cursor, err = requireUUID(args, "cursor")
					if err != nil {
						return nil, err
					}
				}
				return env.Services.Garage.Vehicles(sc, q, false, false)
			},
		},
		{
			Name:        "vehicles_get",
			Description: "Get an eligible inventory item by UUID, including its Garage setup eligibility, capabilities, lifecycle and recent activity. Request identifiers only when needed.",
			InputSchema: schemaObj(map[string]any{
				"id":          propSafeID("Homebox item UUID"),
				"identifiers": propBool("Include VIN, frame number and inventory serial (default false)"),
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
				identifiers, _ := getBool(args, "identifiers")
				return env.Services.Garage.Vehicle(sc, id, identifiers, false)
			},
		},
	}...)
}
