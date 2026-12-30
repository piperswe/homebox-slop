package enrich

import (
	"encoding/json"

	"github.com/google/uuid"
)

// ConversationMode separates public research from private decisions.
type ConversationMode uint8

// Public conversations use the allowlist. Private conversations have no research tools.
const (
	ModePublic ConversationMode = iota
	ModePrivate
)

// ResearchFact refers to a page read in this attempt.
type ResearchFact struct {
	Claim string `json:"claim"`
	Page  string `json:"page"`
}

// PageHandle issues a fresh reference only on a successful read.
func (r *Retrieved) PageHandle(url string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pages == nil {
		r.pages = map[string]string{}
	}
	for {
		h := "P" + uuid.NewString()[:8]
		if _, exists := r.pages[h]; !exists {
			r.pages[h] = url
			return h
		}
	}
}

// PageURL never resolves search results or handles from another attempt.
func (r *Retrieved) PageURL(h string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pages[h]
}

// PublicView rebuilds the entire outbound record from granted structured fields.
func PublicView(rc *RunContext) Inputs {
	fields := map[string]json.RawMessage{}
	for _, key := range []string{"name", "manufacturer", "modelNumber", barcode} {
		class := key
		if key == barcode {
			class = "customFields"
		}
		if rc.Model == nil || !rc.Model.Allows(class) || rc.PhaseOne && key != "name" {
			continue
		}
		var v string
		if json.Unmarshal(rc.Item.Values[key], &v) == nil && rc.Guard.Check(v) == nil {
			fields[key] = writerJSON(v)
		}
	}
	if !rc.PhaseOne {
		if rc.Identity != nil && rc.Model != nil {
			id := *rc.Identity
			id.Conflicts = nil
			id.Basis = ""
			if !rc.Model.Allows("manufacturer") {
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
			fields["identity"] = writerJSON(id)
		}
		rc.publicExtras(fields)
	}
	var decoded any
	if json.Unmarshal(writerJSON(fields), &decoded) != nil {
		return Inputs{Text: "{}"}
	}
	raw := writerJSON(scrubValue(rc.Guard, decoded))
	var clean map[string]json.RawMessage
	_ = json.Unmarshal(raw, &clean)
	return Inputs{Text: string(raw), Values: clean}
}

// PublicFiles attaches only the file stage's projected inventory and policy.
func (rc *RunContext) PublicFiles(policy json.RawMessage) {
	rc.publicData = map[string]json.RawMessage{"files": policy}
}

// ObservedBarcode returns the checked label code for prelookup.
func (rc *RunContext) ObservedBarcode() string { return rc.photoCode }

// LabelFacts publishes only validated observations, after extending the guard.
func (rc *RunContext) LabelFacts(fields map[string]string) {
	rc.photoCode = fields["barcode"]
	rc.publicData = map[string]json.RawMessage{"observations": writerJSON(fields)}
}

func scrubArguments(g Guard, raw json.RawMessage) json.RawMessage {
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return json.RawMessage("{}")
	}
	return writerJSON(scrubValue(g, decoded))
}
