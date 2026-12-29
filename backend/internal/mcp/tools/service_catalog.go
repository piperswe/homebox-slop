package tools

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	catalogExpectedRevision = "expectedRevision"
	catalogMeterID          = "meterId"
	catalogMaxItems         = "maxItems"
)

func catalogTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "vehicles_catalog_identities",
			Description: "Search offline sourced vehicle identities. An identity can support manual maintenance without a matching factory schedule.",
			InputSchema: schemaObj(map[string]any{"kind": propEnum("Vehicle kind", "automobile", "motorcycle", "bicycle"), "search": propStr("Make and model"), "offset": propInt("Page offset", intPtr(0), nil), usageLimit: propInt("Page size", intPtr(1), intPtr(100))}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				auth, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				kind, _ := getString(args, "kind")
				query, _ := getString(args, "search")
				offset, _ := getInt(args, "offset")
				limit, _ := getInt(args, usageLimit)
				return env.Services.Garage.CatalogIdentities(auth, uuid.Nil, uuid.Nil, services.CatalogIdentityQuery{Kind: kind, Search: query, Offset: offset, Limit: limit}, time.Now())
			},
		},
		catalogTool(env, "vehicles_catalog_match", "Match exact vehicle applicability and list missing owner confirmations. A factory build does not confirm installed hardware.", false, false,
			schemaObj(catalogMatchSchema()), (*services.GarageService).CatalogMatches),
		catalogTool(env, "vehicles_catalog_preview", "Preview selected factory recommendations, source changes, and local overrides without saving. Return the preview token for explicit consent.", false, false,
			catalogAdoptionSchema(false), (*services.GarageService).PreviewCatalog),
		catalogTool(env, "vehicles_catalog_adopt", "Apply a reviewed catalog selection to a manufacturer plan. Requires the current preview token and request key.", true, false,
			catalogAdoptionSchema(true), (*services.GarageService).AdoptCatalog),
		catalogTool(env, "vehicles_catalog_observe", "Record a dated model observation on a scoped assembly role. Use confirmableLines from a fresh catalog match to account for replacements dated on or before the observation.", true, true,
			schemaObj(map[string]any{"observedOn": propStr("Local date"), "make": propStr("Assembly manufacturer"), "model": propStr("Model code on the currently fitted assembly"),
				"confidence": propEnum("Observation confidence", "observed", "reported", "unknown"), "evidence": propStr("Owner evidence"), "accountedLineId": propSafeID("Confirmed replacement line"),
				"accountedLineIds":      map[string]any{"type": schemaTypeArray, keyItems: propSafeID("Confirmed replacement line"), catalogMaxItems: 50},
				catalogExpectedRevision: propInt("Current observation revision, or zero", intPtr(0), nil), "requestKey": propStr("Idempotency key")}, "observedOn", "make", "model", "confidence", catalogExpectedRevision, "requestKey"),
			(*services.GarageService).SaveCatalogObservation),
	}
}

func catalogTool[T, R any](env *Env, name, description string, write, role bool, payload map[string]any, call func(*services.GarageService, services.Context, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) ToolDef {
	props := map[string]any{"id": propSafeID("Item UUID"), schedulePayload: payload}
	required := []string{"id", schedulePayload}
	if role {
		props[scheduleRecordArg] = propSafeID("Assembly role UUID")
		required = append(required, scheduleRecordArg)
	}
	return ToolDef{Name: name, Description: description, Write: write, InputSchema: schemaObj(props, required...), Handler: func(ctx context.Context, args map[string]any) (any, error) {
		auth, item, record, err := serviceArgs(ctx, args)
		if err != nil {
			return nil, err
		}
		in, err := decodeUsagePayload[T](args, schedulePayload)
		if err != nil {
			return nil, err
		}
		return call(env.Services.Garage, auth, item, record, in, time.Now())
	}}
}

func catalogMatchSchema() map[string]any {
	answer := propStr("Exact owner-confirmed value as returned by the catalog")
	return map[string]any{"duty": propEnum("Operating duty", "normal", "severe"), "answers": map[string]any{"type": "object", schemaKeyAdditionalProperties: answer}}
}

func catalogAdoptionSchema(write bool) map[string]any {
	props := catalogMatchSchema()
	props["catalogHash"] = propStr("Catalog digest from the match response")
	props["planId"] = propSafeID("Existing manufacturer plan UUID")
	props["expectedPlanRevision"] = propInt("Expected plan revision or zero for a new plan", intPtr(0), nil)
	props["newPlanName"] = propStr("Name for a new manufacturer plan")
	calendar := schemaObj(map[string]any{"months": propInt("Local calendar months", intPtr(0), intPtr(1200)), "days": propInt("Local calendar days", intPtr(0), intPtr(36600)),
		"amount": propStr("Overridden usage amount"), "unit": propStr("Usage unit")}, "months", "days")
	limit := schemaObj(map[string]any{"variant": propEnum("Published interval phase", "initial", "subsequent", "severe_initial", "severe_subsequent"),
		catalogMeterID: propSafeID("Compatible meter UUID"), "baselineReadingId": propSafeID("Verified starting reading UUID"), "baselineLifetime": propStr("Verified starting lifetime amount in the effective interval unit"), "override": calendar}, "variant")
	selection := schemaObj(map[string]any{"key": propStr("Exact catalog rule key"), "ruleId": propSafeID("Existing adopted schedule rule UUID for updates"),
		catalogExpectedRevision: propInt("Existing rule revision or zero", intPtr(0), nil), serviceRoleID: propSafeID("Equipment task position UUID"), "observationRoleId": propSafeID("Current assembly position UUID"),
		"name": propStr("Local rule name"), "baseline": schemaObj(map[string]any{"earliest": propStr("Earliest local date"), "latest": propStr("Latest local date")}, "earliest", "latest"),
		"baselinePhase": propEnum("Evidence for initial or subsequent service", "initial", "subsequent"), "decisionChoice": propEnum("Explicit handling of existing live decisions", "carry", "clear"),
		"limits": map[string]any{"type": schemaTypeArray, keyItems: limit, catalogMaxItems: repo.MaxScheduleLimitVariants}}, "key", catalogExpectedRevision, "baseline", "limits")
	props["selections"] = map[string]any{"type": "array", "minItems": 1, catalogMaxItems: 20, "items": selection}
	required := []string{"duty", "catalogHash", "expectedPlanRevision", "selections"}
	if write {
		props["requestKey"] = propStr("Idempotency key")
		props["previewToken"] = propStr("Token for the exact reviewed preview")
		required = append(required, "requestKey", "previewToken")
	}
	return schemaObj(props, required...)
}
