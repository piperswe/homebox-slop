package stages

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

//go:embed instructions/record.md
var recordInstructions string

const itemReadTool = "item_read"
const pageReadTool = "page_read"
const webSearchTool = "web_search"

func record() enrich.Definition {
	return enrich.Definition{
		Stage: spec.StageRecord, Feature: ai.FeatureEnrichRecord,
		Owns:   []string{"name", "aiDescription", "tags", "custom:*"},
		Tools:  []string{itemReadTool, "tags_tree", "custom_fields_list", webSearchTool, pageReadTool},
		Limits: enrich.Limits{MaxTurns: 20}, Schema: resultSchema(false), Instructions: recordInstructions,
		Inputs: recordInputs, Converse: runRecord,
	}
}

func recordInputs(ctx context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
	in := rc.Item
	if in.Extra != "" {
		in.Extra = "Existing AI description:\n" + in.Extra
	}
	// Values is the fingerprinted snapshot. Avoid hashing its rendered copy
	// a second time: the writer folds committed changes into Values.
	in.Extra = in.Text + "\n" + in.Extra
	in.Text = "Item record"
	if err := addIdentity(&in, rc); err != nil {
		return in, err
	}
	for _, tool := range enrich.ToolsFor(record(), rc) {
		if tool.Spec.Name != "tags_tree" {
			continue
		}
		out, err := tool.Run(ctx, rc, json.RawMessage("{}"))
		if err != nil {
			return in, err
		}
		addTagTree(&in, out.Value)
	}
	return in, nil
}

func addTagTree(in *enrich.Inputs, tree any) {
	in.Extra += "\nCollection tag tree: " + string(encode(tree))
}

func projectedCustom(in enrich.Inputs, c enrich.Change) bool {
	var row struct {
		ID   uuid.UUID
		Name string
	}
	return c.Ref != uuid.Nil && json.Unmarshal(in.Values["custom:"+c.Ref.String()], &row) == nil && row.ID == c.Ref && c.Field == "custom:"+row.Name
}

func runRecord(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext, in enrich.Inputs) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
	if d.Limits.Timeout == 0 {
		d.Limits.Timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, d.Limits.Timeout)
	defer cancel()
	facts, first, total, err := recordResearch(ctx, m, d, rc)
	if err != nil || facts.State == spec.StateRetry {
		return facts, first, total, err
	}
	rc.Mode = enrich.ModePrivate
	d.Tools = []string{itemReadTool, "tags_tree", "custom_fields_list"}
	d.Limits.MaxTurns -= total.Turns
	var evidence []map[string]string
	for _, f := range facts.Facts {
		if url := rc.Retrieved.PageURL(f.Page); url != "" && rc.Guard.Check(f.Claim) == nil && rc.Guard.Check(url) == nil {
			evidence = append(evidence, map[string]string{"claim": f.Claim, "url": url})
		}
	}
	in.Extra += "\nRetrieved evidence: " + string(encode(evidence))
	r, tr, u, err := enrich.RunStage(ctx, rc.Model, d, rc, in)
	tr.Events = append(first.Events, tr.Events...)
	u.Turns += total.Turns
	u.Input += total.Input
	u.Output += total.Output
	u.CostMicros += total.CostMicros
	u.CostKnown = u.CostKnown && total.CostKnown
	if err != nil {
		return r, tr, u, err
	}
	check := func(c *enrich.Change) bool {
		if strings.HasPrefix(c.Field, "custom:") {
			return projectedCustom(in, *c)
		}
		if c.Field == "tags" {
			var ids []uuid.UUID
			return json.Unmarshal(c.Value, &ids) == nil && len(ids) > 0
		}
		var v string
		if json.Unmarshal(c.Value, &v) != nil || strings.TrimSpace(v) == "" {
			return false
		}
		if c.Field == "aiDescription" && rc.Identity != nil && rc.Identity.Level == "family" && !strings.Contains(strings.ToLower(v), "family level") {
			c.Value = encode("Family level. " + v)
		}
		return true
	}
	invalid := enrich.Result{State: spec.StateRetry, Reason: "The model proposed a field or value outside the item record"}
	for i := range r.Changes {
		if !check(&r.Changes[i]) {
			return invalid, tr, u, nil
		}
	}
	for _, a := range r.Asks {
		if a.Change != nil && !check(a.Change) {
			return invalid, tr, u, nil
		}
	}
	return r, tr, u, nil
}

func addIdentity(in *enrich.Inputs, rc *enrich.RunContext) error {
	if rc.Identity != nil && rc.Model != nil {
		id := *rc.Identity
		// Conflicts may contain old values outside this profile's data grant.
		id.Conflicts = nil
		if !rc.Model.Allows(manufacturerKey) {
			id.Brand = ""
			id.ManufacturerDomain = ""
		}
		if !rc.Model.Allows("modelNumber") {
			id.Model = ""
			id.Variant = ""
			id.PartNumber = ""
			id.SettlingMarking = ""
		}
		if !rc.Model.Allows("customFields") {
			id.ProductCode = ""
		}
		raw, err := json.Marshal(id)
		if err != nil {
			return err
		}
		if rc.Guard.Check(string(raw)) == nil {
			in.Extra += "\nProduct identity: " + string(raw)
		}
	}
	return nil
}

//go:embed instructions/record_research.md
var researchInstructions string

func recordResearch(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
	rc.Mode = enrich.ModePublic
	d.Tools = []string{webSearchTool, pageReadTool}
	if len(enrich.ToolsFor(d, rc)) == 0 {
		return enrich.Result{}, enrich.Transcript{}, enrich.Usage{CostKnown: true}, nil
	}
	d.Instructions = researchInstructions
	d.Limits.MaxTurns -= 4
	d.Schema = encode(object(schema{"facts": array(object(schema{"claim": nonblank, "page": nonblank}, "claim", "page"))}, "facts"))
	return enrich.RunStage(ctx, m, d, rc, enrich.PublicView(rc))
}
