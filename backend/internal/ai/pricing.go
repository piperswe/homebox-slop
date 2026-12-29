package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Rates is what a provider's catalog says a model costs. It is evidence for
// an estimate. It never authorizes spending under a limit.
type Rates struct {
	Price
	// ImageInput means image inputs cost extra, at a rate not metered here.
	ImageInput bool `json:"imageInput,omitempty"`
	// Generation means a generated reply can cost extra, for reasoning,
	// tools or other output that is not metered here.
	Generation bool `json:"generation,omitempty"`
	// Opaque means the catalog lists a charge whose meaning is not known.
	Opaque bool `json:"opaque,omitempty"`
}

// Unmetered reports whether some request to this model can cost more than
// the listed rates say.
func (r Rates) Unmetered() bool { return r.ImageInput || r.Generation || r.Opaque }

// rateKind is what one key of a catalog's pricing object charges for.
type rateKind int

const (
	// rateIgnored cannot raise the cost of anything sent from here: a cache
	// discount, and audio input, which no operation sends.
	rateIgnored rateKind = iota
	rateInput
	rateOutput
	rateRequest
	rateImage
	rateGeneration
)

// A key that is not listed has an unknown meaning.
var pricingKeys = map[string]rateKind{
	"prompt": rateInput, "completion": rateOutput, "request": rateRequest,
	"input_cache_read": rateIgnored, "discount": rateIgnored, "audio": rateIgnored, "input_audio_cache": rateIgnored,
	"image": rateImage, "image_token": rateImage,
	"internal_reasoning": rateGeneration, "web_search": rateGeneration, "input_cache_write": rateGeneration,
	"input_cache_write_1h": rateGeneration, "image_output": rateGeneration, "audio_output": rateGeneration,
}

// rates reads a catalog's pricing object, in US dollars per token and per
// request. A model whose metered rates cannot all be read has no price.
func rates(pricing map[string]json.RawMessage) *Rates {
	if len(pricing) == 0 {
		return nil
	}
	out := &Rates{}
	for key, raw := range pricing {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			text = string(raw)
		}
		kind, known := pricingKeys[key]
		// One dollar a token is a million million millionths per million.
		scale := int64(1000000000000)
		if kind == rateRequest {
			scale = 1000000
		}
		value, ok := decimal(json.RawMessage(text), scale)
		metered := known && (kind == rateInput || kind == rateOutput || kind == rateRequest)
		switch {
		case metered && !ok:
			// A negative rate means the price varies by request.
			return nil
		case kind == rateInput && known:
			out.InputPerMillion = &value
		case kind == rateOutput:
			out.OutputPerMillion = &value
		case kind == rateRequest:
			out.Request = &value
		case ok && value == 0, known && kind == rateIgnored, key == "overrides" && slices.Contains([]string{"null", "[]", "{}"}, text):
		case kind == rateImage:
			out.ImageInput = true
		case kind == rateGeneration:
			out.Generation = true
		default:
			out.Opaque = true
		}
	}
	if out.Request == nil && out.InputPerMillion == nil && out.OutputPerMillion == nil {
		return nil
	}
	return out
}

// estimate prices one successful request at catalog rates. It gives no
// figure when a charge may apply that the reply does not measure.
func estimate(op string, r Rates, m measured, image bool) (int64, bool) {
	generated := op == opChat || op == opResponses || op == opDecisions
	if r.Opaque || r.ImageInput && image || r.Generation && generated {
		return 0, false
	}
	input := m.input
	if op == opRerank && input < 0 {
		input = m.total
	}
	// A rerank request is billed for each unit of documents searched.
	requests := int64(1)
	if op == opRerank {
		requests = m.units
	}
	var total int64
	for rate, count := range map[*int64]int64{r.InputPerMillion: input, r.OutputPerMillion: m.output} {
		if rate == nil || *rate == 0 {
			continue
		}
		cost, ok := unitCost(rate, count)
		if !ok {
			return 0, false
		}
		total += cost
	}
	if r.Request != nil && *r.Request != 0 {
		if requests < 1 || requests > 1<<20 || *r.Request > 1000000000 {
			return 0, false
		}
		total += *r.Request * requests
	}
	if total > 1000000000 {
		return 0, false
	}
	return total, true
}

// pictured reports whether a request body carries an image. A body that
// cannot be read counts as carrying one, so the doubt never lowers a cost.
func pictured(payload []byte) bool {
	var body any
	d := json.NewDecoder(bytes.NewReader(payload))
	d.UseNumber()
	if d.Decode(&body) != nil {
		return true
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			return strings.HasPrefix(x, "data:image/")
		case []any:
			return slices.ContainsFunc(x, walk)
		case map[string]any:
			for key, value := range x {
				kind, _ := value.(string)
				if slices.Contains([]string{"image_url", "input_image", "image", "images"}, key) || key == "type" && (kind == "image_url" || kind == "input_image") || walk(value) {
					return true
				}
			}
		}
		return false
	}
	return walk(body)
}

// listed finds the catalog rates of the first name that has them. A name is
// a model ID, or the canonical name that one or more IDs stand for. Several
// IDs with one canonical name must agree on the price, and all be priced.
func listed(models []CatalogEntry, names ...string) (Rates, bool) {
	for _, name := range names {
		if name == "" {
			continue
		}
		var found *Rates
		agreed := true
		for _, e := range models {
			if !e.Available {
				continue
			}
			if e.ID == name && e.Price != nil {
				return *e.Price, true
			}
			if e.CanonicalSlug != name {
				continue
			}
			if e.Price == nil || found != nil && digest(found) != digest(e.Price) {
				agreed = false
			}
			found = e.Price
		}
		if found != nil && agreed {
			return *found, true
		}
	}
	return Rates{}, false
}

// A catalog older than this no longer supports an estimate.
const ratesMaxAge = 48 * time.Hour

// discovered is the catalog price for a request, preferring the model that
// answered to the one that was asked for. It reads only the catalog of this
// connection and key.
func (r route) discovered(ctx context.Context, served string) (Rates, bool) {
	var raw, status string
	var success int64
	err := r.runtime.db.QueryRowContext(ctx, `SELECT snapshot,status,last_success FROM ai_catalogs
 WHERE group_id=$1 AND connection_id=$2 AND scope=$3`, r.scope.Group, r.connection.ID, catalogAccess(r.scope, r.connection, r.target)).Scan(&raw, &status, &success)
	if err != nil || status != "complete" || r.runtime.now().Unix()-success > int64(ratesMaxAge/time.Second) {
		return Rates{}, false
	}
	var models []CatalogEntry
	if json.Unmarshal([]byte(raw), &models) != nil {
		return Rates{}, false
	}
	return listed(models, served, r.profile.Model)
}
