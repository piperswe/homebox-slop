package tools

import (
	"context"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func garageOwnershipTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "vehicles_coverage_lookup",
			Description: "Read warranty limits and registration, inspection and emissions renewal status for an item in the active collection.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				out, err := env.Services.Garage.GarageOwnershipLookup(auth, item, time.Now())
				if ent.IsNotFound(err) {
					return nil, NewStructuredError("not_found", "item not found")
				}
				return out, err
			},
		},
	}
}
