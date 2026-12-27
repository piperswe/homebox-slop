package cables

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const Marker = "marker"
const ExplicitlyUnsupported = "explicitly_unsupported"

// MethodProperties limits observations to what a method can establish.
// Non-performance sources may describe catalog properties but never verify them.
var MethodProperties = map[string][]string{
	"continuity":  {"electrical.continuity", "electrical.wiremap"},
	"resistance":  {"electrical.resistance"},
	"negotiation": {"data.negotiated", "ethernet.link", "usb.pd", "power.voltage", "power.current"},
	"throughput":  {"data.payload"},
	"video":       {"display.mode", "display.alt_mode"},
	"load":        {"power.sustained", "power.voltage", "power.current", "power.cutoff", "power.polarity"},
	"functional":  {"audio.channels", "host.acceptance", "protocol.support"},
	Marker:        {"marker.state", "usb.rate", "usb.version", "usb.pd", "power.rating", "power.voltage", "power.current", "thunderbolt.version", "display.alt_mode"},
}

// TestPresets restrict the available evidence sources, never the outcome.
var TestPresets = map[string][]string{
	"FNIRSI USB-CT1":         {Marker, "continuity", "resistance"},
	"Continuity tester":      {"continuity", "resistance"},
	"E-marker reader":        {Marker},
	"USB functional link":    {"negotiation", "throughput"},
	"HDMI video":             {"video"},
	"Ethernet qualification": {"continuity", "negotiation", "throughput"},
	"Power measurement":      {"negotiation", "load"},
	"Documented claim":       {"manufacturer", "marking", "certification", "inference", "user"},
}

func ValidSource(source, property string) bool {
	switch source {
	case "manufacturer", "marking", "certification", "inference", "user":
		return true
	default:
		return slices.Contains(MethodProperties[source], property)
	}
}

type Scope struct {
	PathID          *uuid.UUID `json:"pathId"          extensions:"x-nullable"`
	EndpointID      *uuid.UUID `json:"endpointId"      extensions:"x-nullable"`
	ConfigurationID *uuid.UUID `json:"configurationId" extensions:"x-nullable"`
	ChannelID       *uuid.UUID `json:"channelId"       extensions:"x-nullable"`
}

type Observation struct {
	Replaces *uuid.UUID `json:"replaces" extensions:"x-nullable"`
	Scope
	Property    string     `json:"property"`
	Source      string     `json:"source"`
	Status      string     `json:"status"`
	Outcome     string     `json:"outcome"`
	Unit        string     `json:"unit"`
	Notes       string     `json:"notes"`
	NumberValue *int64     `json:"numberValue" extensions:"x-nullable"`
	BoolValue   *bool      `json:"boolValue"   extensions:"x-nullable"`
	KeyValue    *string    `json:"keyValue"    extensions:"x-nullable"`
	Members     []string   `json:"members"`
	Mode        *VideoMode `json:"mode"        extensions:"x-nullable"`
	Range       *Interval  `json:"range"       extensions:"x-nullable"`
}

type VideoMode struct {
	Width      int64  `json:"width"`
	Height     int64  `json:"height"`
	RefreshMHZ int64  `json:"refreshMhz"`
	DepthBits  *int64 `json:"depthBits"  extensions:"x-nullable"`
	HDR        string `json:"hdr"`
	Chroma     string `json:"chroma"`
}

type Interval struct {
	Lower          int64 `json:"lower"`
	Upper          int64 `json:"upper"`
	LowerInclusive bool  `json:"lowerInclusive"`
	UpperInclusive bool  `json:"upperInclusive"`
}

func (o Observation) Valid(p Property) bool {
	if p.Key != o.Property || p.Unit != o.Unit || !ValidSource(o.Source, o.Property) || !bounded(o.Notes) {
		return false
	}
	if !slices.Contains([]string{Supported, ExplicitlyUnsupported, Unknown, "not_applicable"}, o.Status) ||
		!slices.Contains([]string{"pass", "fail", "inconclusive", "not_attempted", "error"}, o.Outcome) {
		return false
	}
	if o.ChannelID != nil && o.PathID == nil || o.EndpointID != nil && o.PathID != nil {
		return false
	}
	if o.Source == Marker && o.Property == "marker.state" && o.KeyValue != nil &&
		!slices.Contains([]string{"present", "absent", "unreadable", "not_applicable", "not_tested"}, *o.KeyValue) {
		return false
	}
	kinds := []string{}
	if o.NumberValue != nil {
		kinds = append(kinds, Number)
	}
	if o.BoolValue != nil {
		kinds = append(kinds, "boolean")
	}
	if o.KeyValue != nil {
		kinds = append(kinds, "key")
	}
	if len(o.Members) > 0 {
		kinds = append(kinds, "set")
	}
	if o.Mode != nil {
		kinds = append(kinds, "mode")
	}
	if o.Range != nil {
		kinds = append(kinds, RangeKind)
	}
	if len(kinds) == 0 {
		return o.Status == Unknown || o.Status == "not_applicable" || o.Status == ExplicitlyUnsupported && !slices.Contains([]string{"set", "mode", RangeKind}, p.Kind)
	}
	return o.Status != Unknown && o.Status != "not_applicable" && len(kinds) == 1 && kinds[0] == p.Kind && o.validValue(p)
}

func (o Observation) validValue(p Property) bool {
	switch p.Kind {
	case Number:
		return *o.NumberValue >= 0 || p.Key == "wire.gauge"
	case "key":
		return strings.TrimSpace(*o.KeyValue) != "" && bounded(*o.KeyValue)
	case "set":
		if len(o.Members) > 128 || !bounded(o.Members...) {
			return false
		}
		for i, s := range o.Members {
			if strings.TrimSpace(s) == "" || slices.Contains(o.Members[:i], s) {
				return false
			}
		}
	case "mode":
		m := o.Mode
		return m.Width > 0 && m.Height > 0 && m.RefreshMHZ > 0 && (m.DepthBits == nil || *m.DepthBits > 0) && bounded(m.HDR, m.Chroma)
	case RangeKind:
		r := o.Range
		return r.Lower < r.Upper || r.Lower == r.Upper && r.LowerInclusive && r.UpperInclusive
	}
	return true
}

type Reading struct {
	Observation
	ID         uuid.UUID `json:"id"`
	ObservedAt time.Time `json:"observedAt"`
	Setup      string    `json:"setup"`
	Corrected  bool      `json:"corrected"`
}

type Assessment struct {
	Current     bool `json:"current"`
	Verified    bool `json:"verified"`
	Conflict    bool `json:"conflict"`
	NeedsRetest bool `json:"needsRetest"`
}

func (r Reading) physical() bool {
	return r.Source != Marker && slices.Contains(MethodProperties[r.Source], r.Property)
}

// comparableKey preserves exact modes and scopes. Neither a lower rate nor
// a different installed tip can supersede an observation.
func (r Reading) comparableKey() string {
	o := r.Observation
	o.Replaces = nil
	// A boolean is the result of a test, not a distinct test mode.
	o.BoolValue = nil
	o.Notes, o.Status, o.Outcome = "", "", ""
	o.Members = slices.Clone(o.Members)
	slices.Sort(o.Members)
	b, _ := json.Marshal(o)
	return string(b)
}

type comparison struct{ value, setup string }
type outcomes struct{ passed, failed, negative, priorPass, observedTrue, observedFalse bool }

func (g *outcomes) record(r Reading, verified bool) {
	if verified && r.BoolValue != nil {
		g.observedTrue = g.observedTrue || *r.BoolValue
		g.observedFalse = g.observedFalse || !*r.BoolValue
	}
	g.passed = g.passed || verified
	g.failed = g.failed || r.physical() && r.Outcome == "fail"
	g.negative = g.negative || r.Status == ExplicitlyUnsupported
}

// Assess retains input order. Corrections are explicit, and only a strictly
// later decisive result for the same setup supersedes an operational result.
func Assess(rows []Reading) []Assessment {
	latest := map[comparison]time.Time{}
	groups := map[string]outcomes{}
	keys := make([]comparison, len(rows))
	result := make([]Assessment, len(rows))
	for i, r := range rows {
		if r.Corrected {
			continue
		}
		k := comparison{r.comparableKey(), r.Setup}
		keys[i] = k
		if r.physical() && r.Setup != "" && (r.Outcome == "pass" || r.Outcome == "fail") && r.ObservedAt.After(latest[k]) {
			latest[k] = r.ObservedAt
		}
	}
	for i, r := range rows {
		k := keys[i]
		if r.Corrected {
			continue
		}
		if (r.Outcome == "pass" || r.Outcome == "fail") && r.ObservedAt.Before(latest[k]) {
			if r.Outcome == "pass" && r.Status == Supported {
				g := groups[k.value]
				g.priorPass = true
				groups[k.value] = g
			}
			continue
		}
		a := &result[i]
		a.Current = true
		a.Verified = r.physical() && r.Setup != "" && r.Status == Supported && r.Outcome == "pass"
		g := groups[k.value]
		g.record(r, a.Verified)
		groups[k.value] = g
	}
	for i, a := range result {
		if !a.Current {
			continue
		}
		g := groups[keys[i].value]
		result[i].Conflict = (g.passed || g.priorPass) && (g.failed || g.negative) || g.observedTrue && g.observedFalse
		result[i].NeedsRetest = g.failed
		result[i].Verified = a.Verified && !result[i].Conflict
	}
	return result
}
