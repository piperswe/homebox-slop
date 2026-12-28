package tools

import (
	"context"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	wheelPointOrder = "order"
	wheelMeterID    = "meterId"
	keyReadingID    = "readingId"
	keyPartID       = "partId"
	wheelLocation   = "location"
	wheelRecordID   = "recordId"
)

const wheelMeasurementValue = "value"

func wheelTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_tire_sets", Description: "List tire sets, their physical storage and current mounted positions. Read confirmed distance and gaps with vehicles_component_usage.",
			InputSchema: schemaObj(usageListProps(), "id"),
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
				page, err := env.Services.Garage.TireSets(auth, item, cursor, limit, time.Now())
				if err != nil {
					return nil, err
				}
				return mcpTireSetsPage{
					TireSetsPage: page,
					TireSets:     publicTireSets(page.TireSets),
					MountedSets:  publicTireSets(page.MountedSets),
				}, nil
			},
		},
		{
			Name: "vehicles_wheel_item", Description: "Read the saved specifications of a physical set, wheel, tire or tube.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Inventory item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				view, err := env.Services.Garage.WheelItem(auth, item)
				return publicWheel(view), err
			},
		},
		{
			Name: "vehicles_save_wheel_item", Write: true, Description: "Register or edit specifications for an existing inventory item. Starting distance is recorded separately from confirmed mounted use.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Inventory item UUID"), "specification": wheelItemSchema()}, "id", "specification"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.WheelItemInput](args, "specification")
				if err != nil {
					return nil, err
				}
				view, err := env.Services.Garage.SaveWheelItem(auth, item, in, time.Now())
				return publicWheel(view), err
			},
		},
		{
			Name: "vehicles_wheel_measurements", Description: "Read dated tread or inflation pressure observations, physical tire references and linked service visits.",
			InputSchema: schemaObj(usageListProps(), "id"),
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
				return env.Services.Garage.WheelMeasurements(auth, item, cursor, limit)
			},
		},
		{
			Name: "vehicles_save_wheel_measurement", Write: true, Description: "Record pressure or tread as observed, or correct a measurement using its current revision and reason.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Inventory item UUID"), wheelRecordID: propSafeID("Measurement UUID when correcting"),
				"measurement": wheelMeasurementSchema()}, "id", "measurement"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, id, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.WheelMeasurementInput](args, "measurement")
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.SaveWheelMeasurement(auth, item, id, in, time.Now())
			},
		},
		{
			Name: "vehicles_change_wheel_fitment", Write: true, Description: "Preview or record wheel and tire changes in one installation batch. Review fitment warnings with the owner before confirming.",
			InputSchema: garagePreviewWriteSchema(map[string]any{"command": wheelFitmentSchema(), garagePreviewKey: propBool("Validate without saving")}, "command", "command"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.WheelFitmentInput](args, "command")
				if err != nil {
					return nil, err
				}
				preview, _ := args["preview"].(bool)
				return env.Services.Garage.ChangeWheelFitment(auth, in, preview, time.Now())
			},
		},
	}
}

// The shallow JSON fields suppress private terms promoted by WheelSpec.
type mcpWheelItem struct {
	repo.WheelItemView
	WarrantyDistance *string `json:"warrantyDistance,omitempty"`
	WarrantyUnit     *string `json:"warrantyUnit,omitempty"`
	WarrantyMonths   *int    `json:"warrantyMonths,omitempty"`
	WarrantyNotes    *string `json:"warrantyNotes,omitempty"`
}

func publicWheel(view *repo.WheelItemView) *mcpWheelItem {
	if view == nil {
		return nil
	}
	return &mcpWheelItem{WheelItemView: *view}
}

type mcpTireSet struct {
	mcpWheelItem
	Mount *repo.InstallationView `json:"mount,omitempty"`
}

type mcpTireSetsPage struct {
	repo.TireSetsPage
	TireSets    []mcpTireSet `json:"tireSets"`
	MountedSets []mcpTireSet `json:"mountedSets"`
}

func publicTireSets(sets []repo.TireSetView) []mcpTireSet {
	if sets == nil {
		return nil
	}
	out := make([]mcpTireSet, len(sets))
	for i, set := range sets {
		out[i] = mcpTireSet{mcpWheelItem: mcpWheelItem{WheelItemView: set.WheelItemView}, Mount: set.Mount}
	}
	return out
}

func wheelItemSchema() map[string]any {
	return schemaObj(map[string]any{
		serviceRequestKey: propStr("Unique retry key"), serviceExpectedRevision: propInt("Current revision, or zero when registering", intPtr(0), nil),
		"itemId":              propSafeID("Read-only inventory item UUID"),
		"name":                propStr("Read-only inventory name"),
		attachmentRevisionKey: propInt("Read-only revision of this view. Use expectedRevision for edits", intPtr(0), nil),
		"lifecycle":           propStr("Read-only inventory lifecycle"),
		"storage": nullableSchema(schemaObj(map[string]any{
			"id": propSafeID("Read-only storage location UUID"), "name": propStr("Read-only storage location name"),
		}, "id", "name")),
		"kind":      propEnum("Physical inventory kind", garage.WheelSetKind, garage.WheelKind, garage.TireKind, garage.InnerTubeKind),
		"layout":    propStr("Vehicle layout key for a set"),
		"positions": map[string]any{"type": schemaTypeArray, keyItems: propStr("Covered position key"), keyMaxItems: 4},
		"size":      propStr("Size as marked"), "rearSize": propStr("Rear size if staggered"),
		"construction": propStr("Construction as marked"), "loadRating": propStr("Load rating"), "speedRating": propStr("Speed rating"),
		"manufactureCode": propStr("Manufacturing code"), "manufacturedOn": propStr("Manufacturing date, if known"),
		"direction":       propEnum("Direction markings", "", "directional", "non_directional"),
		"breakInDistance": propStr("Recorded break-in limit"), "breakInUnit": propStr("mi or km"),
		"startingDistance": nullableSchema(schemaObj(map[string]any{wheelMeasurementValue: propStr("Exact use before the tracked fitments"),
			"unit": propStr("mi or km"), "complete": propBool("Whether prior use is complete")}, wheelMeasurementValue, "unit")),
	}, "kind", serviceRequestKey, serviceExpectedRevision)
}

func wheelDayPointSchema() map[string]any {
	return schemaObj(map[string]any{"date": propStr("YYYY-MM-DD"), "time": propNullableStr("Optional local time in HH:MM"),
		wheelPointOrder: propInt("Same-day order", intPtr(1), intPtr(1000000))}, "date", wheelPointOrder)
}

func wheelMeasurementSchema() map[string]any {
	return schemaObj(map[string]any{
		serviceRequestKey: propStr("Unique retry key"), serviceExpectedRevision: propInt("Current revision, or zero when recording", intPtr(0), nil),
		"at": wheelDayPointSchema(), "kind": propEnum("Measurement kind", garage.WheelPressure, garage.WheelTread),
		wheelMeasurementValue: propStr("Exact observed decimal"), "unit": propEnum("Observed unit", "kPa", "kpa", "psi", "bar", "mm", "in", "in_32"),
		"basis": propEnum("Pressure basis", "", "cold", "hot", "unknown"), wheelLocation: propStr("Tread measurement location"),
		"position": propStr("Wheel position at measurement"), "tireId": propNullableID("Physical tire UUID when known"),
		"positionOnly": propBool("Record the position without claiming the physical tire identity"),
		"lineId":       propNullableID("Related measurement or inspection service line"), "reason": propStr("Correction reason"),
	}, serviceRequestKey, serviceExpectedRevision, "at", "kind", wheelMeasurementValue, "unit")
}

func wheelFitmentSchema() map[string]any {
	boundary := schemaObj(map[string]any{wheelMeterID: propSafeID("Host meter UUID"), keyReadingID: propSafeID("Confirmed reading UUID")}, wheelMeterID, keyReadingID)
	readings := nullableSchema(map[string]any{"type": schemaTypeArray, keyItems: boundary, keyMaxItems: 25})
	change := schemaObj(map[string]any{
		"kind": propEnum("Fitment change", "fit", "remove", "transfer"), keyPartID: propSafeID("Registered wheel item UUID"),
		"installationId": propNullableID("Current installation of the part"), serviceExpectedRevision: propInt("Current installation revision", intPtr(0), nil),
		"hostId": propNullableID("Destination inventory item UUID"), "position": propStr("Position on the destination, empty for a whole set"),
		"at": wheelDayPointSchema(), "observed": propBool("First observed mounted, with original fit date unknown"),
		"adapterId": propNullableID("Adapter item UUID"), "fitLineId": propNullableID("Fitting service line UUID"), "removalLineId": propNullableID("Removal service line UUID"),
		"fitReadings": readings, "removalReadings": readings, "fitOdometerHost": propNullableID("Host of an odometer supplied in this command"),
		"removalOdometerHost": propNullableID("Host of an odometer supplied in this command"),
	}, "kind", keyPartID, "at")
	odometer := schemaObj(map[string]any{"hostId": propSafeID("Host item UUID"), keyReadingID: propNullableID("Existing reading UUID"),
		wheelMeterID: propNullableID("Distance counter UUID"), "confirmSameDay": propBool("Confirm a new reading on the same day"),
		"observation": nullableSchema(schemaObj(map[string]any{"at": wheelDayPointSchema(), "rawValue": propStr("Exact odometer value"), "unit": propEnum("Distance unit", "mi", "km")},
			"at", "rawValue", "unit")),
	}, "hostId")
	return schemaObj(map[string]any{serviceRequestKey: propStr("Unique retry key"), "reason": propStr("Explain this fitment"),
		"rotate": propBool("Exchange positions within one vehicle or wheel set"), "confirmWarnings": propBool("The owner reviewed and confirmed the fitment warnings"),
		"changes":   map[string]any{"type": schemaTypeArray, keyItems: change, keyMaxItems: 25},
		"odometers": nullableSchema(map[string]any{"type": schemaTypeArray, keyItems: odometer, keyMaxItems: 25}),
	}, "changes")
}
