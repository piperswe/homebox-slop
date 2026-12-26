package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func energyTools(env *Env) []ToolDef {
	timestamp := propStr("The observation timestamp in RFC 3339, with a time-zone offset")
	stream := propEnum("Energy stream", "fuel", "charging")
	history := usageListProps()
	history["stream"] = stream
	history["from"] = propStr("First collection-local date, inclusive")
	history["through"] = propStr("Last collection-local date, inclusive")
	return []ToolDef{
		{
			Name: "vehicles_energy_history", Description: "Read fuel or charging observations, costs and comparable intervals. Includes known data gaps and excludes station names.",
			InputSchema: schemaObj(history, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, "cursor")
				if err != nil {
					return nil, err
				}
				from, _ := getString(args, "from")
				through, _ := getString(args, "through")
				stream, _ := getString(args, "stream")
				limit, _ := getInt(args, usageLimit)
				period := garage.EnergyPeriod{From: from, Through: through, Stream: garage.EnergyStream(stream)}
				return env.Services.Garage.EnergyHistory(sc, id, period, cursor, limit, false)
			},
		},
		{
			Name: "vehicles_energy_sources", Description: "Find matching readings and unlinked existing expenses for one fuel stop or charge session.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Vehicle item UUID"), "stream": stream, "at": timestamp}, "id", "stream", "at"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				raw, _ := getString(args, "at")
				at, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					return nil, fmt.Errorf("%w: enter an RFC 3339 timestamp", garage.ErrEnergyInput)
				}
				stream, _ := getString(args, "stream")
				return env.Services.Garage.EnergySources(sc, id, garage.EnergyStream(stream), at)
			},
		},
		{
			Name: "vehicles_energy_save", Write: true,
			Description: "Record or correct one fuel stop or charge session. Link an existing compatible expense or record one price for a new stop.",
			InputSchema: schemaObj(map[string]any{
				"id":      propSafeID("Vehicle item UUID"),
				"eventId": propSafeID("Energy event UUID when correcting"),
				"record": schemaObj(map[string]any{
					"at":                    timestamp,
					"stream":                stream,
					"energyType":            propEnum("Energy type", "gasoline", "diesel", "ethanol", "lpg", "other", "electricity"),
					"quantity":              propStr("Exact positive quantity, up to six decimal places"),
					"unit":                  propEnum("Observed unit", "L", "gal_us", "gal_imp", "kWh"),
					"basis":                 propEnum("Dispensed fuel, wall energy or battery energy", "dispensed", "wall", "battery"),
					"full":                  propBool("Confirmed full tank or battery at the end"),
					"endCharge":             propInt("Optional battery percentage at the end", intPtr(1), intPtr(100)),
					"gapBefore":             propBool("An unrecorded stop or session precedes this one"),
					keyReadingID:            propNullableID("Distance reading observed at this event"),
					"expenseId":             propSafeID("Unlinked matching expense UUID; omit on edit to keep the existing link"),
					catalogExpectedRevision: propInt("Zero for a new event, current revision for an edit", intPtr(0), nil),
					serviceRequestKey:       propStr("Unique retry key"),
					"price": schemaObj(map[string]any{
						"amount":      propStr("Decimal amount as a string, zero for free; omit if unknown"),
						currencyField: propStr("Currency code, defaulting to the collection currency"),
					}),
				}, "at", "stream", "energyType", "quantity", "unit", "basis", "full", catalogExpectedRevision, serviceRequestKey),
			}, "id", "record"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				eventID, err := optionalUsageID(args, "eventId")
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.EnergyUpdate](args, "record")
				if err != nil {
					return nil, err
				}
				if in.Station != nil {
					return nil, fmt.Errorf("%w: station is a private collection field", garage.ErrEnergyInput)
				}
				return env.Services.Garage.SaveEnergy(sc, id, eventID, in, time.Now())
			},
		},
		{
			Name: "vehicles_energy_delete", Write: true,
			Description: "Remove one energy observation. This retains its expense and marks a gap in the measurement stream.",
			InputSchema: schemaObj(map[string]any{
				"id":                    propSafeID("Vehicle item UUID"),
				"eventId":               propSafeID("Energy event UUID"),
				catalogExpectedRevision: propInt("Current event revision", intPtr(1), nil),
				serviceRequestKey:       propStr("Unique retry key"),
			}, "id", "eventId", catalogExpectedRevision, serviceRequestKey),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				eventID, err := requireUUID(args, "eventId")
				if err != nil {
					return nil, err
				}
				revision, _ := getInt(args, catalogExpectedRevision)
				key, _ := getString(args, serviceRequestKey)
				in := repo.EnergyRemoval{ExpectedRevision: revision, RequestKey: key}
				if err := env.Services.Garage.RemoveEnergy(sc, id, eventID, in, time.Now()); err != nil {
					return nil, err
				}
				return map[string]any{"id": eventID, "removed": true}, nil
			},
		},
	}
}
