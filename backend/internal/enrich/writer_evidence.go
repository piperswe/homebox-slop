package enrich

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// A question outlives the attempt-local ledger. Persist only the subset
// actually validated for this proposal, never the whole projected input.
type proposal struct {
	Profile *profileProposal `json:"profile,omitempty"`
	Change
	Revision time.Time         `json:"revision"`
	Latest   uuid.UUID         `json:"latest,omitzero"`
	Held     map[string]string `json:"held,omitempty"`
	Image    bool              `json:"image,omitempty"`
	Move     *sectionMove      `json:"move,omitempty"`
}

func inputDigest(raw json.RawMessage) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func heldFieldAllowed(field string) bool {
	switch field {
	case serial, barcode, "purchasePrice", "purchaseDate", "warrantyExpires", "marketValue":
		return false
	default:
		return true
	}
}

func (s *stageWrite) evidence(c Change, e Evidence) (Evidence, bool) {
	if s.rc.Guard.Check(e.Note) != nil {
		e.Note = ""
	}
	out := Evidence{Kind: e.Kind, Note: e.Note}
	// Title and fetched-at are not supplied by the retrieval ledger. They
	// cannot be asserted by a model. Reject mixed locators, even if one is real.
	if strings.HasPrefix(e.Kind, "lookup:") && e.Field == "" {
		e.Field = c.Field
	}
	n := 0
	for _, present := range []bool{e.URL != "", e.AttachmentID != nil, e.ReceiptID != nil, e.Field != ""} {
		if present {
			n++
		}
	}
	if n != 1 {
		return Evidence{}, false
	}
	r := s.rc.Retrieved
	switch {
	case e.Kind == heldItem && e.Field != "":
		if !heldFieldAllowed(c.Field) {
			return Evidence{}, false
		}
		raw := s.in.Values[e.Field]
		if len(raw) == 0 || !nonemptyInput(e.Field, raw) || snapshotValue(s.item, e.Field) == nil {
			return Evidence{}, false
		}
		out.Field = e.Field
	case r == nil:
		return Evidence{}, false
	case e.Kind == heldItem && e.AttachmentID != nil && r.HasID(*e.AttachmentID):
		out.AttachmentID = e.AttachmentID
	case e.Kind == heldItem && e.ReceiptID != nil && r.HasID(*e.ReceiptID):
		out.ReceiptID = e.ReceiptID
	case e.Kind == "retrieved" && e.URL != "" && r.HasURL(e.URL) && s.rc.Guard.Check(e.URL) == nil:
		out.URL = urlKey(e.URL)
	case strings.HasPrefix(e.Kind, "lookup:") && e.Field == c.Field && r.HasLookup(strings.TrimPrefix(e.Kind, "lookup:"), c.Field) && s.rc.Guard.Check(e.Kind) == nil:
		out.Field = c.Field
	default:
		return Evidence{}, false
	}
	return out, true
}

func nonemptyInput(key string, raw json.RawMessage) bool {
	if strings.HasPrefix(key, customPrefix) {
		var f projectedField
		return json.Unmarshal(raw, &f) == nil && strings.TrimSpace(f.Value) != ""
	}
	if key == tagField {
		var tags map[uuid.UUID]string
		return json.Unmarshal(raw, &tags) == nil && len(tags) > 0
	}
	return strings.TrimSpace(asText(raw)) != ""
}

func (s *stageWrite) validate(p *proposal, extra []Evidence) ([]Evidence, string, error) {
	c := &p.Change
	if reason := fieldAllowed(s.def, s.retired, *c); reason != "" {
		return nil, reason, nil
	}
	switch c.Basis {
	case "observed", "inferred", "manufacturer", "receipt":
	default:
		return nil, "unsupported basis", nil
	}
	if c.Source.Kind == "" && len(extra) > 0 {
		c.Source, extra = extra[0], extra[1:]
	}
	var checked []Evidence
	for _, source := range append([]Evidence{c.Source}, extra...) {
		e, ok := s.evidence(*c, source)
		if !ok {
			return nil, "source was not retrieved in this run", nil
		}
		if e.Kind == heldItem && e.Field != "" {
			if p.Held == nil {
				p.Held = make(map[string]string)
			}
			p.Held[e.Field] = inputDigest(s.in.Values[e.Field])
		}
		checked = append(checked, e)
	}
	c.Source = checked[0]
	p.Image = c.Source.AttachmentID != nil && s.rc.Retrieved.HasImage(*c.Source.AttachmentID)
	if s.rc.Guard.Check(c.Note) != nil {
		c.Note = ""
	}
	if s.rc.Guard.Check(c.Field) != nil || c.Field != serial && s.rc.Guard.Check(asText(c.Value)) != nil {
		return nil, "private identifier", nil
	}
	reason, err := normalizeChange(s.tx, s.item, c, s.move != nil)
	return checked, reason, err
}

func (p proposal) staleEvidence(item repo.EntityOut) bool {
	for k, raw := range p.Held {
		if raw != inputDigest(snapshotValue(item, k)) {
			return true
		}
	}
	return false
}

// Never copy rejected model text to an unrestricted stage row.
func (s *stageWrite) reject(c Change, reason string) {
	if s.rc.Guard.Check(c.Field) != nil {
		c.Field = ""
	}
	c.Note = ""
	c.Source = Evidence{}
	c.Basis = ""
	if !json.Valid(c.Value) || s.rc.Guard.Check(asText(c.Value)) != nil || asText(c.Value) == "" {
		c.Value = nil
	}
	s.decision.Rejected = append(s.decision.Rejected, classified(c, reason))
}

func safeResult(g Guard, r Result) Result {
	out := Result{State: r.State, Reason: r.Reason}
	if g.Check(out.Reason) != nil {
		out.Reason = "The model could not settle the variant."
	}
	if r.Identity != nil {
		id := *r.Identity
		for _, v := range []*string{&id.Brand, &id.Model, &id.Variant, &id.PartNumber, &id.ProductCode, &id.Category, &id.Level, &id.SettlingMarking, &id.ManufacturerDomain} {
			if g.Check(*v) != nil {
				*v = ""
			}
		}
		id.Conflicts = nil
		for _, c := range r.Identity.Conflicts {
			if g.Check(c.Field) == nil && g.Check(c.Current) == nil && g.Check(c.Proposed) == nil {
				id.Conflicts = append(id.Conflicts, c)
			}
		}
		out.Identity = &id
	}
	for _, v := range r.Platforms {
		v.Handle = ""
		if g.Check(string(writerJSON(v))) == nil {
			out.Platforms = append(out.Platforms, v)
		}
	}
	for k, v := range r.Notes {
		if g.Check(k) == nil && g.Check(v) == nil {
			if out.Notes == nil {
				out.Notes = map[string]string{}
			}
			out.Notes[k] = v
		}
	}
	return out
}
