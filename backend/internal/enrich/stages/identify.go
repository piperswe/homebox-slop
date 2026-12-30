package stages

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

//go:embed instructions/identify.md
var identifyInstructions string

func identify() enrich.Definition {
	return enrich.Definition{Stage: spec.StageIdentify, Feature: ai.FeatureEnrichIdentify, Owns: []string{manufacturerKey, "modelNumber", serialNumberKey, "productBarcode"},
		Tools:  []string{"item_read", "attachments_list", "photo_full", "barcode_lookup", "vin_decode", "duplicates_search", "web_search", "page_read"},
		Limits: enrich.Limits{MaxTurns: 16}, Schema: resultSchema(true), Instructions: identifyInstructions, Inputs: identifyInputs, Converse: runIdentify, Restore: RestoreObservations, Skip: SkipIdentify}
}

func identifyInputs(ctx context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
	in := rc.Item
	if rc.Model == nil || !rc.Model.Allows("photos") || rc.Repos == nil || rc.Repos.Attachments == nil {
		return in, nil
	}
	a := rc.Repos.Attachments
	rows, err := a.ListOriginals(ctx, rc.GroupID, rc.EntityID)
	if err != nil {
		return in, err
	}
	rows = slices.DeleteFunc(rows, func(row *ent.Attachment) bool {
		skip := row.Type == attachment.TypePhoto && !a.ProductPhoto(ctx, rc.GroupID, row)
		in.SkippedReceipt = in.SkippedReceipt || skip
		return skip
	})
	err = addPhotos(&in, rows, func(row *ent.Attachment) ([]byte, error) {
		return a.PhotoThumbnail(ctx, rc.GroupID, rc.EntityID, row.ID)
	})
	return in, err
}

func addPhotos(in *enrich.Inputs, rows []*ent.Attachment, read func(*ent.Attachment) ([]byte, error)) error {
	slices.SortFunc(rows, func(a, b *ent.Attachment) int {
		if a.Primary != b.Primary {
			if a.Primary {
				return -1
			}
			return 1
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	var ids []uuid.UUID
	for _, row := range rows {
		if row.Type != attachment.TypePhoto {
			continue
		}
		ids = append(ids, row.ID)
		if len(in.Images) >= ai.MaxTurnImages-1 {
			continue
		}
		data, err := read(row)
		if err != nil {
			return err
		}
		in.Images = append(in.Images, data)
		in.ImageIDs = append(in.ImageIDs, row.ID)
	}
	in.PhotoIDs = ids
	if len(ids) > 0 {
		in.Extra += "\nPhoto IDs in display order: " + string(encode(ids))
	}
	return nil
}

// researchText is the item as the research conversation sees it: the
// projected values without the serial and without notes, which are free text
// a member wrote for themselves. Both stay in Values for the writer and the
// fingerprint.
func researchText(in enrich.Inputs) string {
	_, serial := in.Values[serialNumberKey]
	_, notes := in.Values[notesKey]
	if !serial && !notes {
		return in.Text
	}
	public := make(map[string]json.RawMessage, len(in.Values))
	for key, value := range in.Values {
		if key != serialNumberKey && key != notesKey && key != "aiDescription" {
			public[key] = value
		}
	}
	return string(encode(public))
}

const notesKey = "notes"

func observationAAD(rc *enrich.RunContext) []byte {
	return []byte(rc.GroupID.String() + "/observations/" + rc.EntityID.String())
}

func encodeObservations(rc *enrich.RunContext, o enrich.Observations) ([]byte, error) {
	data := encode(o)
	if rc.Runtime == nil {
		return nil, ai.ErrKey
	}
	sealed, err := rc.Runtime.Seal(observationAAD(rc), data)
	if errors.Is(err, ai.ErrKey) {
		return data, nil
	}
	return sealed, err
}

func observe(rc *enrich.RunContext, o enrich.Observations) {
	rc.Guard.Observe(enrich.ObservedSecrets(o.Serial, o.Model, o.Barcode, o.Labels))
}

// RestoreObservations extends the guard before projection or outbound calls,
// including on a memory hit. A missing payload cannot justify skipping photos.
func RestoreObservations(rc *enrich.RunContext, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if !json.Valid(data) {
		if rc.Runtime == nil {
			return ai.ErrKey
		}
		plain, err := rc.Runtime.Unseal(observationAAD(rc), data)
		if err != nil {
			return err
		}
		data = plain
	}
	var o enrich.Observations
	if err := json.Unmarshal(data, &o); err != nil {
		return err
	}
	observe(rc, o)
	return nil
}

func photoDefinition(d enrich.Definition) enrich.Definition {
	d.Tools = []string{"attachments_list", "photo_full"}
	d.Instructions = "Read the labels, model plates and markings in these photos. Use photo_full once if needed. Transcribe only observed facts. Never guess a serial. For a serial, give its original photo UUID as serialPhotoId. Use empty strings for missing facts and include all relevant label text in labels."
	d.Schema = encode(object(schema{"serialPhotoId": text, brandKey: text, modelKey: text, "serial": text, barcodeKey: text, "labels": array(text)}, brandKey, modelKey, "serial", barcodeKey, "labels"))
	d.Limits.MaxTurns-- // leave a turn for the product decision
	return d
}

func runIdentify(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext, in enrich.Inputs) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Limits.Timeout)
	defer cancel()
	var first enrich.Transcript
	total := enrich.Usage{CostKnown: true}
	var obs *enrich.Observations
	rc.PhaseOne = false
	if len(in.Images) > 0 && m.Allows("photos") {
		rc.PhaseOne = true
		r, tr, u, err := enrich.RunStage(ctx, m, photoDefinition(d), rc, in)
		rc.PhaseOne = false
		if err != nil || r.Observations == nil {
			return r, tr, u, err
		}
		first, total, obs = tr, u, r.Observations
		observe(rc, *obs)
		if rc.Repos != nil && rc.Repos.Enrich != nil {
			data, e := encodeObservations(rc, *obs)
			if e != nil {
				return enrich.Result{}, first, total, e
			}
			if e = rc.Repos.Enrich.SaveObservations(ctx, rc.GroupID, rc.RunID, rc.Token, data); e != nil {
				return enrich.Result{}, first, total, e
			}
		}
		d.Limits.MaxTurns -= u.Turns
		addObservations(rc, &in, *obs)
	}
	photoIDs := in.ImageIDs
	in.Images = nil
	in.ImageIDs = nil
	// From here the model can search and read pages. It gets no serial and
	// no notes to be talked into sending: matching outbound text cannot catch
	// what a hostile page asks for in pieces or encoded.
	in.Text = researchText(in)
	if err := prelookup(ctx, rc, &in); err != nil {
		return enrich.Result{}, first, total, err
	}
	r, tr, u, err := enrich.RunStage(ctx, rc.Model, d, rc, in)
	tr.Events = append(first.Events, tr.Events...)
	u.Turns += total.Turns
	u.Input += total.Input
	u.Output += total.Output
	u.CostMicros += total.CostMicros
	u.CostKnown = u.CostKnown && total.CostKnown
	if err == nil {
		in.ImageIDs = photoIDs
		identifyChanges(&r, in, obs, rc)
		if in.SkippedReceipt {
			if r.Notes == nil {
				r.Notes = map[string]string{}
			}
			r.Notes["photos"] = "A photo was skipped because it is a receipt"
		}
	}
	return r, tr, u, err
}

func addObservations(rc *enrich.RunContext, in *enrich.Inputs, o enrich.Observations) {
	public := map[string]string{}
	for k, v := range map[string]string{brandKey: o.Brand, modelKey: o.Model, barcodeKey: o.Barcode} {
		if v != "" && rc.Guard.Check(v) == nil && (k != barcodeKey || rc.Model.Allows("customFields")) {
			public[k] = v
		}
	}
	in.Extra += "\nLabel observations: " + string(encode(public))
}

// SkipIdentify requires photo observations even if older memory has a matching fingerprint.
func SkipIdentify(_ *enrich.RunContext, m repo.EnrichMemory, in enrich.Inputs, fingerprint string, force bool, _ time.Time) bool {
	return (len(in.Images) == 0 || len(m.Secrets) > 0) && enrich.SkipByMemory(m, fingerprint, force)
}

func prelookup(ctx context.Context, rc *enrich.RunContext, in *enrich.Inputs) error {
	var code string
	_ = json.Unmarshal(in.Values["productBarcode"], &code)
	for _, tool := range enrich.ToolsFor(identify(), rc) {
		args := json.RawMessage("{}")
		switch tool.Spec.Name {
		case "barcode_lookup":
			if !gtin.Valid(code) || !rc.Model.Allows("customFields") {
				continue
			}
			args = encode(map[string]string{barcodeKey: code})
		case "vin_decode":
		default:
			continue
		}
		out, err := tool.Run(ctx, rc, args)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, sources.ErrReservation) || enrich.PauseReason(err) != "" {
				return err
			}
			continue
		}
		in.Text += "\nLookup results (" + tool.Spec.Name + "): " + string(encode(out.Value))
	}
	return nil
}

func identifyChanges(r *enrich.Result, in enrich.Inputs, obs *enrich.Observations, rc *enrich.RunContext) {
	var current string
	_ = json.Unmarshal(in.Values[manufacturerKey], &current)
	r.Asks = slices.DeleteFunc(r.Asks, func(a enrich.Ask) bool { return a.Change != nil && a.Change.Field == serialNumberKey })
	changes := r.Changes
	r.Changes = nil
	for _, c := range changes {
		var value string
		_ = json.Unmarshal(c.Value, &value)
		if c.Field == manufacturerKey && strings.TrimSpace(current) != "" && !strings.EqualFold(current, value) {
			r.Asks = append(r.Asks, enrich.Ask{Kind: spec.QuestionOverwrite, Subject: c.Field, Change: &c})
			continue
		}
		if c.Field != serialNumberKey {
			r.Changes = append(r.Changes, c)
		}
	}
	// Never send the serial back to the research model. A single pictured
	// source is unambiguous. Do not invent attribution across several photos.
	if _, ok := in.Values[serialNumberKey]; ok && obs != nil && obs.Serial != "" && r.State == spec.StateVerified {
		id := obs.SerialPhotoID
		if id == uuid.Nil && len(in.ImageIDs) == 1 {
			id = in.ImageIDs[0]
		}
		if rc.Retrieved.HasImage(id) {
			r.Changes = append(r.Changes, enrich.Change{Field: serialNumberKey, Value: encode(obs.Serial), Basis: "observed", Source: enrich.Evidence{Kind: "held_item", AttachmentID: &id}})
		}
	}
}
