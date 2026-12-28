package tools

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	serviceRoleID           = "roleId"
	serviceDayOrder         = "order"
	serviceCursor           = "cursor"
	serviceRequestKey       = "requestKey"
	serviceExpectedRevision = "expectedRevision"
)

func serviceTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name: "vehicles_service_history", Description: "List completed visits and unreconciled historical evidence for a Homebox item. Unknown dates and costs remain unknown.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Item UUID"), serviceCursor: propSafeID("Next visit cursor"),
				"historicalCursor": propSafeID("Next historical cursor"), usageLimit: propInt("Page size", intPtr(1), intPtr(100)),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				visit, err := optionalUsageID(args, serviceCursor)
				if err != nil {
					return nil, err
				}
				history, err := optionalUsageID(args, "historicalCursor")
				if err != nil {
					return nil, err
				}
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.ServiceHistory(auth, item, visit, history, limit, time.Now())
			},
		},
		{
			Name: "vehicles_service_operations", Description: "List operation revisions, typed fields and suggested operations for an item.",
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Item UUID"), "q": propStr("Search names, categories and aliases"),
				"customOnly":    propBool("Show only collection-defined operations"),
				"suggestedOnly": propBool("Show operations suggested for the vehicle's equipment"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				operations, err := env.Services.Garage.ServiceOperations(auth, item)
				if err != nil {
					return nil, err
				}
				query, _ := getString(args, "q")
				suggestedOnly, _ := getBool(args, "suggestedOnly")
				customOnly, _ := getBool(args, "customOnly")
				return slices.DeleteFunc(operations, func(op repo.ServiceOperation) bool {
					aliases := op.Aliases
					if op.DisplayLabel != "" {
						aliases = append(slices.Clone(aliases), op.DisplayLabel)
					}
					return (customOnly && !op.Custom) || (suggestedOnly && !op.Suggested) || !garage.SearchOperation(op.OperationDefinition, aliases, query)
				}), nil
			},
		},
		{
			Name: "vehicles_service_operation_save", Write: true,
			Description: "Create or revise a collection-defined service operation. Use a custom. key and the current revision when updating.",
			InputSchema: schemaObj(map[string]any{schedulePayload: customServiceOperationSchema()}, schedulePayload),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				in, err := decodeUsagePayload[repo.OperationUpdate](args, schedulePayload)
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.SaveServiceOperation(auth, in, time.Now())
			},
		},
		{
			Name: "vehicles_equipment_roles", Description: "List reusable component roles and positions scoped to this item.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.EquipmentRoles(auth, item)
			},
		},
		scheduleWriteTool("vehicles_equipment_role_save", "Create or update a component role for this item. The component must match the operation used with the role. A different component or position requires a new role.",
			scheduleWriteSchema(map[string]any{
				"name": propStr("Role name"), "component": propStr("Component key from the service operation"),
				"position": propStr("Optional position key"), "retired": propBool("Retire a role without deleting history"),
			}, "name", "component"), false, false, env, (*services.GarageService).SaveEquipmentRole),
		{
			Name: "vehicles_service_receipt_details", Description: "List receipt detail keys, revisions, fields and amount policies. Receipt details cannot complete service or represent installation evidence.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID")}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, _, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				if _, err := env.Services.Garage.ServiceOperations(auth, item); err != nil {
					return nil, err
				}
				return garage.ReceiptDetails(), nil
			},
		},
		{
			Name:        "vehicles_get_service_visit",
			Description: "Read an authorized service visit including line IDs, recorded answers, price breakdowns, and attachment references.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID"), "recordId": propSafeID("Visit UUID")}, "id", "recordId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				return env.Services.Garage.ServiceVisit(auth, item, record)
			},
		},

		{
			Name: "vehicles_log_service", Write: true,
			Description: "Preview or save a completed service visit. New visits need a title, date, payer and cost kind. To edit, supply the visit ID and revision. A price edit replaces the cost kind, transaction currency, total, and optional conversion as one unit. Resend the confirmed conversion and its source if they still apply. Other omitted fields stay unchanged. Supply lineId to retain a row. A supplied lines array replaces the work list. Set replaceReceiptLines when intentionally replacing the receipt rows too. A supplied evidence array replaces the evidence list.",
			InputSchema: garagePreviewWriteSchema(map[string]any{"id": propSafeID("Item UUID"), "recordId": propSafeID("Visit UUID when editing"),
				"preview": propBool("Run full validation and return the preview without saving"), "visit": serviceVisitSchema()}, "visit", "id", "visit"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				visit, err := decodeUsagePayload[repo.ServiceVisitInput](args, "visit")
				if err != nil {
					return nil, err
				}
				if record != uuid.Nil {
					if raw, ok := args["visit"].(map[string]any); ok {
						visit.EditFields = make(map[string]bool, len(raw))
						for key := range raw {
							visit.EditFields[key] = true
						}
					}
				}
				preview, _ := args["preview"].(bool)
				return env.Services.Garage.SaveServiceVisit(auth, item, record, visit, preview, time.Now())
			},
		},
		{
			Name: "vehicles_delete_service", Write: true,
			Annotations: &ToolAnnotations{Destructive: true},
			Description: "Delete one standalone structured service visit after reviewing its effects. Its confirmed readings and attachments are preserved.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID"), "recordId": propSafeID("Visit UUID"),
				serviceRequestKey: propStr("Unique retry key"), serviceExpectedRevision: propInt("Current revision", intPtr(1), nil)},
				"id", "recordId", serviceRequestKey, serviceExpectedRevision),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				key, _ := args[serviceRequestKey].(string)
				revision, _ := getInt(args, serviceExpectedRevision)
				err = env.Services.Garage.DeleteServiceVisit(auth, item, record, repo.ServiceCommand{RequestKey: key, ExpectedRevision: revision}, time.Now())
				return map[string]any{"id": record, resDeleted: err == nil}, err
			},
		},
		{
			Name: "vehicles_reconcile_service_history", Write: true,
			Description: "Reconcile reported service to an exact day within its date bounds while preserving original evidence and payer.",
			InputSchema: schemaObj(map[string]any{"id": propSafeID("Item UUID"), "recordId": propSafeID("Historical event UUID"),
				serviceRequestKey: propStr("Unique retry key"), serviceExpectedRevision: propInt("Current revision", intPtr(1), nil),
				"date": propStr("Exact completed date in YYYY-MM-DD"), "readingId": propSafeID("Independently confirmed reading UUID")},
				"id", "recordId", serviceRequestKey, serviceExpectedRevision, "date"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, item, record, err := serviceArgs(ctx, args)
				if err != nil {
					return nil, err
				}
				key, _ := args[serviceRequestKey].(string)
				revision, _ := getInt(args, serviceExpectedRevision)
				date, _ := args["date"].(string)
				in := repo.ReconcileServiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: key, ExpectedRevision: revision}, Date: date}
				if _, present := args["readingId"]; present {
					reading, err := requireUUID(args, "readingId")
					if err != nil {
						return nil, err
					}
					in.Reading = &repo.VisitReading{ReadingID: &reading}
				}
				return env.Services.Garage.ReconcileHistoricalService(auth, item, record, in, time.Now())
			},
		},
	}
}

func serviceArgs(ctx context.Context, args map[string]any) (services.Context, uuid.UUID, uuid.UUID, error) {
	auth, err := authContext(ctx)
	if err != nil {
		return auth, uuid.Nil, uuid.Nil, err
	}
	item, err := requireUUID(args, "id")
	if err != nil {
		return auth, uuid.Nil, uuid.Nil, err
	}
	record, err := optionalUsageID(args, "recordId")
	return auth, item, record, err
}

const requiredKey = "required"

func customServiceOperationSchema() map[string]any {
	field := schemaObj(map[string]any{
		"id": propStr("Stable field key"), "label": propStr("Field label"),
		"type":  propEnum("Field type", "text", "date", "boolean", "enum", "number", "integer"),
		"units": propStrArray("Accepted unit keys", garage.MaxServiceFieldUnits), "choices": propStrArray("Accepted enum values", garage.MaxServiceFieldChoices),
		requiredKey: propBool("Require an answer"),
	}, "id", "label", "type")
	definition := schemaObj(map[string]any{
		"key": propStr("Stable key beginning with custom."), "label": propStr("Operation label"),
		"component": propStr("Component key"), "category": propStr("Operation category"),
		"action": propStr("Action key"), "effect": propStr("Completion effect key"),
		"kinds": propStrArray("Vehicle kinds used for suggestions", 3), "positions": propStrArray("Allowed positions", garage.MaxServiceOperationPositions),
		fieldsKey: map[string]any{"type": schemaTypeArray, keyItems: field, keyMaxItems: garage.MaxServiceOperationFields},
	}, "key", "label", "component", "category", "action", "effect")
	return scheduleWriteSchema(map[string]any{"definition": definition, "retired": propBool("Retire the operation without deleting history")}, "definition")
}

func serviceVisitSchema() map[string]any {
	const maxCost = 1000000000000
	amount := propInt("Amount in exact integer minor units", intPtr(0), intPtr(maxCost))
	answer := schemaObj(map[string]any{"value": propStr("Typed value, encoded as a string"), "unit": propStr("Catalog unit key")}, "value")
	stock := schemaObj(map[string]any{"itemId": propSafeID("Tracked supply item UUID"), "quantity": propStr("Exact decimal quantity consumed"),
		"existingPurchase": propBool("Reference the existing purchase and exclude its parts price from this line")}, "itemId", "quantity")
	newPart := schemaObj(map[string]any{"name": propStr("New part name"), "manufacturer": propStr("Manufacturer"),
		keyModelNumber: propStr("Recorded model code"), "serialNumber": propStr("Recorded serial number")}, "name")
	partAction := schemaObj(map[string]any{
		"kind": propEnum("Installation effect on this operation", "fit", "remove"), "partId": propSafeID("Existing physical part UUID"),
		"newPart": newPart, "installationId": propSafeID("Existing installation for removal"),
		"adapterId":             propSafeID("Optional adapter item UUID for a fit"),
		serviceExpectedRevision: propInt("Current installation revision for removal", intPtr(0), nil),
		serviceDayOrder:         propInt("Same-day installation order", intPtr(1), intPtr(1000000)), "time": propStr("Local event time HH:MM"),
		"readings": map[string]any{"type": schemaTypeArray, keyItems: schemaObj(map[string]any{
			"meterId": propSafeID("Meter UUID"), "readingId": propSafeID("Confirmed reading UUID"),
		}, "meterId", "readingId"), keyMaxItems: 25},
	}, "kind", serviceDayOrder)
	line := schemaObj(map[string]any{
		"operationKey": propStr("Service operation or receipt detail key"), "operationRevision": propInt("Catalog revision", intPtr(1), nil),
		"lineId": propSafeID("Existing line UUID to retain its identity"), serviceRoleID: propSafeID("Equipment role UUID"), "answers": map[string]any{"type": "object", schemaKeyAdditionalProperties: answer},
		"followUp": propBool("Request follow-up"), "notes": propStr("Line notes"),
		"amountMinor": propInt("Signed amount in integer minor units", intPtr(-maxCost), intPtr(maxCost)), "partsMinor": amount,
		"laborMinor": amount, "discountMinor": propInt("Discount in signed integer minor units", intPtr(-maxCost), intPtr(0)),
		"stock":       map[string]any{"type": schemaTypeArray, keyItems: stock, keyMaxItems: 25},
		"partActions": map[string]any{"type": schemaTypeArray, keyItems: partAction, keyMaxItems: 25},
		"physicalTarget": schemaObj(map[string]any{"partId": propSafeID("Physical part UUID"),
			"installationId": propSafeID("Installation during this service")}, "partId"),
		"relatedLine": schemaObj(map[string]any{
			"index": propInt("Zero-based index in the submitted lines. An empty object clears the link.", intPtr(0), intPtr(99)),
		}),
	}, "operationKey", "operationRevision")
	evidence := schemaObj(map[string]any{"attachmentId": propSafeID("Existing attachment UUID"),
		"kind": propEnum("Evidence type", "receipt", "service_history")}, "attachmentId", "kind")
	observation := schemaObj(map[string]any{"at": schemaObj(map[string]any{"date": propStr("YYYY-MM-DD"), "time": propStr("HH:MM"),
		serviceDayOrder: propInt("Same-day order", intPtr(1), intPtr(1000000))}, "date", serviceDayOrder),
		"rawValue": propStr("Decimal observation"), "unit": propStr("Meter unit key")}, "at", "rawValue", "unit")
	reading := schemaObj(map[string]any{
		"readingId": propSafeID("Existing reading"), "meterId": propSafeID("Counter UUID"),
		"observation": observation, "confirmSameDay": propBool("Accept a separate, explicitly ordered same-day reading"),
	})
	reading["type"] = []string{"object", "null"}
	converted := schemaObj(map[string]any{
		"amountMinor":      amount,
		currencyField:      propStr("Collection currency"),
		"currencyExponent": propInt("Confirmed collection-currency precision", intPtr(0), intPtr(garage.MaxCurrencyExponent)),
	}, "amountMinor", currencyField, "currencyExponent")
	converted["type"] = []string{schemaTypeObject, "null"}

	return schemaObj(map[string]any{
		serviceRequestKey: propStr("Unique retry key; required unless preview is true"), serviceExpectedRevision: propInt("Current revision for edit", intPtr(0), nil),
		"legacyEntryId":     propSafeID("Plain maintenance entry UUID to enrich"),
		"confirmLegacyDate": propBool("Confirm the actual completion day on enrichment"),
		"title":             propStr("Visit title"), "notes": propStr("Visit notes"), "date": propStr("YYYY-MM-DD completion date"),
		"providerId": propNullableID("Provider UUID, or null to clear"), "invoiceNumber": propStr("Invoice reference"),
		"payer":       propEnum("Payer", "current_owner", "previous_owner", "unknown"),
		"costKind":    propEnum("Cost kind", "actual", "no_charge", "estimate", "unknown"),
		currencyField: propStr("Transaction currency when priced"), "totalMinor": amount,
		"converted": converted, "conversionSource": propStr("Evidence for the confirmed conversion"),
		"lines":               map[string]any{"type": schemaTypeArray, keyItems: line, keyMaxItems: 100},
		"replaceReceiptLines": propBool("Remove omitted receipt rows when replacing the lines array"),
		"evidence":            map[string]any{"type": schemaTypeArray, keyItems: evidence, keyMaxItems: 25},
		"reading":             reading,
	})
}
