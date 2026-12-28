package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const usageLimit = "limit"

func usageTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "meters_list", Description: "List the meters for a Homebox item, and eligible units for creating a meter.",
			InputSchema: schemaObj(usageListProps(), "id"),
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
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.Meters(sc, id, cursor, limit, time.Now())
			},
		},
		{
			Name: "meters_history", Description: "Get confirmed meter history, observed readings, known accumulated usage and any forecast.",
			InputSchema: schemaObj(usageListProps("meterId"), "id", "meterId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, meterID, err := usageIDs(args)
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, "cursor")
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.MeterHistory(sc, id, meterID, cursor, limit, time.Now())
			},
		},
		{
			Name: "meters_save", Write: true,
			Description: "Create a meter, or update a meter with its UUID and current revision. Check meters_list for eligible units.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Homebox item UUID"), "meterId": propSafeID("Meter UUID when editing"),
				"settings": schemaObj(map[string]any{
					"name":                  propStr("A name such as Odometer, Riding hours or Engine hours"),
					"dimension":             propStr("distance, duration, cycles or volume"),
					"mode":                  propStr("counter for absolute readings or trips for distinct increments"),
					"displayUnit":           propStr("Unit key"),
					"primary":               propBool("Set this distance counter as the primary odometer"),
					"priorKnown":            propBool("Existing counter reliably measures this item's lifetime since new"),
					"annualUse":             propNullableStr("Annual use in display units, empty to clear, omitted to keep"),
					"requestKey":            propStr("Unique retry key for this command"),
					serviceExpectedRevision: propInt("Current meter revision when editing, zero for a new meter", intPtr(0), nil),
				}, "name", "dimension", "mode", "displayUnit", "requestKey"),
			}, "id", "settings"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				meterID, err := optionalUsageID(args, "meterId")
				if err != nil {
					return nil, err
				}
				settings, err := decodeUsagePayload[repo.MeterUpdate](args, "settings")
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.SaveMeter(sc, id, meterID, settings, time.Now())
			},
		},
		readingTool(env, "meters_record_reading", "Record a confirmed observation or trip on one item meter. Supply readingId, revision and reason to correct history, or preview to check the change without saving.", false),
		readingTool(env, "vehicles_record_odometer", "Record a confirmed distance observation on a tracked vehicle's primary odometer. Create the primary distance counter with meters_save if needed. Use preview to review a replacement or rollover.", true),
		{
			Name: "meters_reading_corrections", Description: "List the attributable audit trail for one meter reading, including its before and after observations.",
			InputSchema: schemaObj(usageListProps("meterId", "readingId"), "id", "meterId", "readingId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, meterID, err := usageIDs(args)
				if err != nil {
					return nil, err
				}
				readingID, err := requireUUID(args, "readingId")
				if err != nil {
					return nil, err
				}
				cursor, err := optionalUsageID(args, "cursor")
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ReadingCorrections(sc, id, meterID, readingID, cursor, limit)
			},
		},
	}
}

func usageListProps(ids ...string) map[string]any {
	props := map[string]any{
		"id":       propSafeID("Homebox item UUID"),
		"cursor":   propSafeID("Cursor returned by the preceding page"),
		usageLimit: propInt("Page size (default 30)", intPtr(1), intPtr(100)),
	}
	for _, key := range ids {
		props[key] = propSafeID("UUID from the meter or reading response")
	}
	return props
}

func usageIDs(args map[string]any) (uuid.UUID, uuid.UUID, error) {
	item, err := requireUUID(args, "id")
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	meter, err := requireUUID(args, "meterId")
	return item, meter, err
}

func optionalUsageID(args map[string]any, key string) (uuid.UUID, error) {
	if _, ok := args[key]; !ok {
		return uuid.Nil, nil
	}
	id, err := requireUUID(args, key)
	if err == nil && id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%s must identify an existing record", key)
	}
	return id, err
}

func decodeUsagePayload[T any](args map[string]any, key string) (T, error) {
	var out T
	payload, ok := args[key].(map[string]any)
	if !ok {
		return out, fmt.Errorf("%s must be an object", key)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

func usagePointSchema() map[string]any {
	return schemaObj(map[string]any{
		"date":  propStr("Local observation date in YYYY-MM-DD form"),
		"time":  propNullableStr("Optional local time in HH:MM form"),
		"order": propInt("Explicit order on the observation date", intPtr(1), intPtr(1_000_000)),
	}, "date", "order")
}

func nullableSchema(schema map[string]any) map[string]any {
	schema["type"] = []string{schema["type"].(string), "null"}
	return schema
}

const (
	garagePreviewKey        = "preview"
	garageSchemaRequiredKey = "required"
)

// garagePreviewWriteSchema keeps preview calls available without a retry key
// but requires one in the nested payload before any saving call is dispatched.
func garagePreviewWriteSchema(props map[string]any, payload string, required ...string) map[string]any {
	schema := schemaObj(props, required...)
	schema["anyOf"] = []map[string]any{
		{
			garageSchemaRequiredKey: []string{garagePreviewKey},
			schemaKeyProperties: map[string]any{
				garagePreviewKey: map[string]any{"const": true},
			},
		},
		{
			schemaKeyProperties: map[string]any{
				payload: map[string]any{
					garageSchemaRequiredKey: []string{serviceRequestKey},
					schemaKeyProperties: map[string]any{
						serviceRequestKey: map[string]any{"type": schemaTypeString, "minLength": 1},
					},
				},
			},
		},
	}
	return schema
}

func readingTool(env *Env, name, description string, odometer bool) ToolDef {
	observation := map[string]any{
		"at":         usagePointSchema(),
		"rawValue":   propStr("Exact observed decimal as a string, including any leading zeroes"),
		"unit":       propStr("Unit key, such as mi, km, h, min, cycles, L or gal_us"),
		"requestKey": propStr("Unique retry key; required unless preview is true"),
		"sourceKey":  propNullableStr("Optional permanent source key for deduplication"),
		"transition": nullableSchema(schemaObj(map[string]any{
			"kind":       propStr("Confirm rollover or replacement"),
			"unit":       propStr("Unit of the additional counter values"),
			"capacity":   propNullableStr("Exclusive rollover capacity, such as 100000 for a five-digit counter"),
			"priorFinal": propNullableStr("Optional final reading on the old counter during replacement"),
			"newStart":   propNullableStr("Optional initial reading on the new counter during replacement"),
		}, "kind", "unit")),
	}
	props := map[string]any{
		"id":      propSafeID("Homebox item UUID"),
		"reading": schemaObj(observation, "at", "rawValue", "unit"),
		"preview": propBool("Validate and calculate usage without saving"),
	}
	required := []string{"id", "reading"}
	if !odometer {
		props["meterId"] = propSafeID("Meter UUID")
		props["readingId"] = propSafeID("Existing reading UUID when correcting")
		observation["tripStart"] = nullableSchema(usagePointSchema())
		observation[serviceExpectedRevision] = propInt("Current reading revision when correcting or zero when recording", intPtr(0), nil)
		observation["reason"] = propNullableStr("Reason for the correction")
		required = append(required, "meterId")
	}
	return ToolDef{
		Name: name, Description: description, Write: true, InputSchema: garagePreviewWriteSchema(props, "reading", required...),
		Handler: func(ctx context.Context, args map[string]any) (any, error) {
			sc, err := authContext(ctx)
			if err != nil {
				return nil, err
			}
			id, err := requireUUID(args, "id")
			if err != nil {
				return nil, err
			}
			change := repo.UsageReadingChange{ItemID: id, Odometer: odometer}
			if !odometer {
				change.MeterID, err = requireUUID(args, "meterId")
				if err != nil {
					return nil, err
				}
				change.ReadingID, err = optionalUsageID(args, "readingId")
				if err != nil {
					return nil, err
				}
			}
			change.Update, err = decodeUsagePayload[repo.ReadingUpdate](args, "reading")
			if err != nil {
				return nil, err
			}
			preview, _ := getBool(args, "preview")
			if preview {
				return env.Services.Garage.PreviewReading(sc, change, time.Now())
			}
			return env.Services.Garage.RecordReading(sc, change, time.Now())
		},
	}
}
