package stages

import (
	"context"
	_ "embed"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

//go:embed instructions/cable.md
var cableInstructions string

func profileChanges(fields []string) schema {
	proof := object(schema{"kind": enum("retrieved"), "url": nonblank}, "kind", "url")
	value := schema{"oneOf": []schema{nonblank, {"type": "integer", "minimum": 1}, array(nonblank)}}
	return array(object(schema{fieldKey: enum(fields...), profileValueKey: value, "source": proof, "basis": enum(manufacturerKey), "note": nonblank}, fieldKey, profileValueKey, "source", "basis", "note"))
}

func cable() enrich.Definition {
	fields := []string{"cable:kind", "cable:lengthMm", "cable:colors", "cable:construction", "cable:shielding", "cable:jacket", "cable:environmentRating", "cable:endpoints"}
	props := schema{stateKey: enum("verified", "unresolved", "search_exhausted", "retry"), profileReasonKey: text, "changes": profileChanges(fields)}
	return enrich.Definition{Stage: enrich.StageCable, Feature: ai.FeatureEnrichCable, Owns: fields, Tools: []string{itemReadTool, "cable_profile", "cable_catalog", pageReadTool}, Limits: enrich.Limits{MaxTurns: 16}, Schema: encode(object(props, stateKey, profileReasonKey)), Instructions: cableInstructions, Inputs: func(ctx context.Context, rc *enrich.RunContext) (enrich.Inputs, error) { return rc.CableInputs(ctx) }, Converse: runCable}
}
func runCable(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext, in enrich.Inputs) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
	if r := rc.ProfileBlocker(); r != nil {
		return *r, enrich.Transcript{}, enrich.Usage{CostKnown: true}, nil
	}
	return enrich.RunStage(ctx, m, d, rc, in)
}

const profileValueKey = "value"
const profileReasonKey = "reason"
const stateKey = "state"
