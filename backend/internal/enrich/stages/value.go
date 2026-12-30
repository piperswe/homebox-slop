package stages

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

//go:embed instructions/value.md
var valueInstructions string

func value() enrich.Definition {
	const stateKey, requiredKey, readItem = "state", "required", "item_read"
	listings := array(nonblank)
	listings["maxItems"] = 3
	listings["uniqueItems"] = true
	proposal := object(schema{"amount": nonblank, "currency": nonblank, "basis": enum("asking", "guide", "mixed", "limited"), "listings": listings, "limitation": text, "adjustments": text, "scope": enum("standalone", "includes_children", "included_in_parent"), "ownership": enum("personal", "employer", "other")}, "amount", "currency", "basis", "listings", "limitation", "adjustments", "scope", "ownership")
	result := object(schema{stateKey: enum("verified", "search_exhausted", "retry"), "reason": text, "value": proposal}, stateKey, "reason")
	result["oneOf"] = []schema{{properties: schema{stateKey: enum("verified")}, requiredKey: []string{"value"}}, {properties: schema{stateKey: enum("search_exhausted", "retry")}, "not": schema{requiredKey: []string{"value"}}}}
	return enrich.Definition{Stage: enrich.StageValue, Feature: ai.FeatureEnrichValue, Owns: []string{"marketValue"}, Tools: []string{readItem, "listings_search", "web_search", "page_read"}, Limits: enrich.Limits{MaxTurns: 20}, Instructions: valueInstructions, Schema: encode(result), Skip: enrich.SkipValue, Inputs: valueInputs}
}

// The record name is already in the guarded item projection. Never forward
// Identify's other fields, even to profiles that allow custom fields.
func valueInputs(_ context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
	in := rc.Item
	if rc.Identity == nil || rc.Model == nil {
		return in, nil
	}
	fields := map[string]string{}
	for key, v := range map[string]string{manufacturerKey: rc.Identity.Brand, "modelNumber": rc.Identity.Model} {
		if v != "" && rc.Model.Allows(key) && rc.Guard.Check(v) == nil {
			fields[key] = v
		}
	}
	if len(fields) != 0 {
		b, err := json.Marshal(fields)
		if err != nil {
			return in, err
		}
		in.Extra = "Product identity: " + string(b)
	}
	return in, nil
}
