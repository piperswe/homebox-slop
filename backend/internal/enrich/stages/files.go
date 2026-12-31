package stages

import (
	"context"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

//go:embed instructions/documents.md
var documentInstructions string

//go:embed instructions/drivers.md
var driverInstructions string

var documentCategories = []string{"manual", "service_manual", "technical_reference", "datasheet", "safety_regulatory", "installation_instructions", "parts_catalog", "schematic", "mechanical_drawing", "compatibility_reference"}

func documents() enrich.Definition {
	return fileDefinition(spec.StageDocuments, ai.FeatureEnrichDocuments, documentInstructions, documentCategories, settleDocuments)
}

func drivers() enrich.Definition {
	return fileDefinition(spec.StageDrivers, ai.FeatureEnrichDrivers, driverInstructions, []string{"driver", "firmware", "software", "release_notes"}, settleDrivers)
}

func fileDefinition(stage spec.Stage, feature, instructions string, cats []string, settle func(*enrich.RunContext, enrich.Result, *enrich.FilePlan)) enrich.Definition {
	d := enrich.Definition{Stage: stage, Feature: feature, Instructions: instructions, Tools: []string{"item_read", "web_search", "page_read", "download", "archive_find"}, Limits: enrich.Limits{MaxTurns: 24, Timeout: 10 * time.Minute}, Schema: fileSchema(cats, stage), Settle: settle, Converse: runFiles}
	for _, c := range cats {
		d.Owns = append(d.Owns, "attachment:"+c, "link:"+c)
	}
	if stage == spec.StageDrivers {
		d.Tools = append(d.Tools, "hardware_id")
		d.Owns = append(d.Owns, "manifest:drivers")
	}
	d.Files = func(items []repo.EnrichAttachment, s repo.EnrichSettings) json.RawMessage {
		public, _ := enrich.FileInputs(d, items, s)
		return public
	}
	d.Inputs = func(ctx context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
		in := rc.Item
		in.Values = maps.Clone(in.Values)
		if in.Values == nil {
			in.Values = map[string]json.RawMessage{}
		}
		in.Text = "Item record"
		in.Extra = rc.Item.Text
		if err := addIdentity(&in, rc); err != nil {
			return in, err
		}
		var items []repo.EnrichAttachment
		if rc.Repos != nil {
			var err error
			items, err = rc.Repos.Enrich.Attachments(ctx, rc.GroupID, rc.EntityID)
			if err != nil {
				return in, err
			}
		}
		public, private := enrich.FileInputs(d, items, rc.Settings)
		in.Values["files:"+string(stage)] = private
		policy := encode(schema{"existing": public, "trustedDomains": rc.Settings.TrustedDomains, "approvedArchives": rc.Settings.ApprovedArchives, "maxFileBytes": rc.Settings.MaxFileBytes, "maxItemBytes": rc.Settings.MaxItemBytes})
		if rc.Guard.Check(string(policy)) == nil {
			rc.PublicFiles(policy)
		}
		return in, nil
	}
	return d
}

func fileSchema(categories []string, stage spec.Stage) json.RawMessage {
	source := object(schema{"kind": enum("retrieved"), "url": nonblank}, "kind", "url")
	version := maps.Clone(text)
	version["pattern"] = "^$|" + spec.VersionPattern
	file := object(schema{"handle": text, "category": enum(categories...), "title": nonblank, "version": version, "platform": enum(append(spec.Platforms(), "")...), "page": text, "source": source}, "category", "title", "source")
	props := schema{"state": enum("verified", "not_applicable", "unresolved", "search_exhausted", "retry"), "reason": text, "files": array(file)}
	if stage == spec.StageGarage {
		props["changes"] = profileChanges(vehicleFields)
	}
	if stage == spec.StageWarranty {
		props["warranty"] = warrantySchema()
	}
	if stage == spec.StageDrivers {
		props["platforms"] = array(object(schema{"platform": enum(spec.Platforms()...), "architecture": enum(spec.Architectures()...), "status": enum(spec.PlatformStatuses()...), "version": version, "handle": text, "url": text}, "platform", "architecture", "status"))
	}
	return encode(object(props, "state", "reason"))
}

func runFiles(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext, in enrich.Inputs) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
	r, tr, u, err := enrich.RunStage(ctx, m, d, rc, in)
	for _, f := range r.Files {
		if !slices.Contains(d.Owns, "attachment:"+f.Category) {
			return enrich.Result{State: spec.StateRetry, Reason: "Outside this stage's categories"}, tr, u, err
		}
	}
	return r, tr, u, err
}

func settleDocuments(_ *enrich.RunContext, _ enrich.Result, p *enrich.FilePlan) {
	if p.State != spec.StateVerified {
		return
	}
	for _, o := range p.Outcomes {
		if o.Skipped == "" || o.Skipped == "Already attached" {
			return
		}
	}
	for _, a := range p.Current {
		if a.Basis != "manifest" && slices.Contains(documentCategories, a.Category) {
			return
		}
	}
	p.State, p.Reason = spec.StateUnresolved, "No document was attached"
}

func settleDrivers(_ *enrich.RunContext, _ enrich.Result, p *enrich.FilePlan) {
	for _, v := range p.Platforms {
		switch v.Status {
		case "retry":
			p.State, p.Reason = spec.StateRetry, "A platform needs another search"
			return
		case "revision_needed":
			p.State, p.Reason = spec.StateUnresolved, "The hardware revision is needed to pick a driver"
		}
	}
	if p.State == spec.StateNotApplicable && strings.TrimSpace(p.Reason) == "" {
		p.State, p.Reason = spec.StateUnresolved, "A reason is needed when drivers do not apply"
	}
}
