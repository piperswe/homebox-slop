package cables

import (
	"slices"
	"strings"

	"github.com/google/uuid"
)

const (
	Verified    = "verified"
	Claimed     = "claimed"
	Certified   = "certified"
	AnyEvidence = "any"
)

type Requirement struct {
	Property    string     `json:"property"`
	Evidence    string     `json:"evidence"`
	Comparator  string     `json:"comparator"`
	Unit        string     `json:"unit"`
	NumberValue *int64     `json:"numberValue" extensions:"x-nullable"`
	BoolValue   *bool      `json:"boolValue"   extensions:"x-nullable"`
	KeyValue    *string    `json:"keyValue"    extensions:"x-nullable"`
	Mode        *VideoMode `json:"mode"        extensions:"x-nullable"`
	Members     []string   `json:"members"`
}

func (q Requirement) Valid(c Catalog) bool {
	i := slices.IndexFunc(c.Properties, func(p Property) bool { return p.Key == q.Property })
	if i < 0 || !slices.Contains([]string{Verified, Claimed, Certified, Marker, AnyEvidence}, q.Evidence) {
		return false
	}
	p := c.Properties[i]
	if p.Unit != q.Unit {
		return false
	}
	switch q.Comparator {
	case Unknown, "unsupported":
		return q.NumberValue == nil && q.BoolValue == nil && q.KeyValue == nil && q.Mode == nil && len(q.Members) == 0
	case "gte", "lte", "gt", "lt":
		if p.Kind != Number {
			return false
		}
	case "contains":
		if p.Kind == RangeKind {
			return q.NumberValue != nil && q.BoolValue == nil && q.Mode == nil && q.KeyValue == nil && len(q.Members) == 0
		}
		if p.Kind != "set" {
			return false
		}
	case "eq", "ne":
		if p.Kind == RangeKind {
			return false
		}
	default:
		return false
	}
	o := Observation{Property: q.Property, Unit: q.Unit, Source: "user", Outcome: "not_attempted", Status: Supported, NumberValue: q.NumberValue, BoolValue: q.BoolValue, KeyValue: q.KeyValue, Mode: q.Mode, Members: q.Members}
	return o.Valid(p)
}

func (q Requirement) matchesValue(o Observation) bool {
	if o.Property != q.Property || o.Unit != q.Unit {
		return false
	}
	var equal bool
	switch {
	case q.NumberValue != nil && o.Range != nil && q.Comparator == "contains":
		return o.Range.contains(*q.NumberValue)
	case q.NumberValue != nil && o.NumberValue != nil:
		n, target := *o.NumberValue, *q.NumberValue
		switch q.Comparator {
		case "gte":
			return n >= target
		case "lte":
			return n <= target
		case "gt":
			return n > target
		case "lt":
			return n < target
		}
		equal = n == target
	case q.BoolValue != nil && o.BoolValue != nil:
		equal = *q.BoolValue == *o.BoolValue
	case q.KeyValue != nil && o.KeyValue != nil:
		equal = *q.KeyValue == *o.KeyValue
	case q.Mode != nil && o.Mode != nil:
		return q.matchesMode(o.Mode)
	case len(q.Members) > 0 && len(o.Members) > 0:
		equal = q.Comparator == "contains" || len(q.Members) == len(o.Members)
		for _, s := range q.Members {
			equal = equal && slices.Contains(o.Members, s)
		}
	default:
		return false
	}
	return equal != (q.Comparator == "ne")
}

type Fact struct {
	Reading
	Assessment
}

func (q Requirement) accepts(f Fact) bool {
	// Verified describes positive support only. A successful physical
	// absence check supplies evidence specifically for a negative query.
	negative := q.Comparator == "unsupported" && f.Status == ExplicitlyUnsupported && f.physical() && f.Setup != "" && f.Outcome == "pass"
	switch q.Evidence {
	case Verified:
		return f.Verified || negative
	case Claimed:
		return f.Source == "manufacturer" || f.Source == "marking" || f.Source == "user"
	case Certified:
		return f.Source == "certification"
	case Marker:
		return f.Source == Marker
	case AnyEvidence:
		return f.Verified || negative || !f.physical() && f.Source != "inference"
	}
	return false
}

type EndFilter struct {
	Connector   string `json:"connector"`
	Termination string `json:"termination"`
	Role        string `json:"role"`
	Subtype     string `json:"subtype"`
}

func (q EndFilter) matches(e Endpoint) bool {
	return (q.Connector == "" || q.Connector == e.Connector) && (q.Termination == "" || q.Termination == e.Termination) && (q.Role == "" || q.Role == e.Role) && (q.Subtype == "" || q.Subtype == e.Subtype)
}

type Specification struct {
	From           EndFilter     `json:"from"`
	To             EndFilter     `json:"to"`
	Directional    bool          `json:"directional"`
	PathKind       string        `json:"pathKind"`
	Protocol       string        `json:"protocol"`
	Signals        []string      `json:"signals"`
	Requirements   []Requirement `json:"requirements"`
	IncludeUnknown bool          `json:"includeUnknown"`
}

type Match struct {
	PathID          *uuid.UUID  `json:"pathId"          extensions:"x-nullable"`
	ConfigurationID *uuid.UUID  `json:"configurationId" extensions:"x-nullable"`
	Assertions      []uuid.UUID `json:"assertions"`
	Missing         []string    `json:"missing"`
}

func (q Specification) matchesPath(p Path, a, b Endpoint) bool {
	if q.PathKind != "" && q.PathKind != p.Kind || q.Protocol != "" && !slices.ContainsFunc(p.Protocols, func(v string) bool { return strings.EqualFold(v, q.Protocol) }) {
		return false
	}
	for _, signal := range q.Signals {
		if !slices.ContainsFunc(p.Channels, func(c Channel) bool { return c.Signal == signal }) {
			return false
		}
	}
	forward := !q.Directional || p.Direction == "both" || p.Direction == "forward"
	reverse := !q.Directional || p.Direction == "both" || p.Direction == "reverse"
	return forward && q.From.matches(a) && q.To.matches(b) || reverse && q.From.matches(b) && q.To.matches(a)
}

// MatchProfile considers each path and installed configuration independently.
// A simple two-ended lead needs no fabricated path for unordered pair lookup.
func (q Specification) MatchProfile(p Profile, facts []Fact) (Match, bool) {
	ends := map[uuid.UUID]Endpoint{}
	for _, e := range p.Endpoints {
		ends[e.ID] = e
	}
	paths := p.Paths
	if len(paths) == 0 {
		switch {
		case len(p.Endpoints) == 2:
			paths = []Path{{From: p.Endpoints[0].ID, To: p.Endpoints[1].ID}}
		case q.From == (EndFilter{}) && q.To == (EndFilter{}):
			paths = []Path{{}}
		default:
			return Match{}, false
		}
	}
	configs := p.Configurations
	if len(configs) == 0 {
		configs = []Configuration{{}}
	}
	var best Match
	for _, path := range paths {
		if !q.matchesPath(path, ends[path.From], ends[path.To]) {
			continue
		}
		for _, config := range configs {
			if path.ConfigurationID != nil && *path.ConfigurationID != config.ID {
				continue
			}
			m, ok := q.matchFacts(path, config.ID, facts)
			if !ok {
				continue
			}
			if len(m.Missing) == 0 {
				return m, true
			}
			if best.Missing == nil || len(m.Missing) < len(best.Missing) {
				best = m
			}
		}
	}
	return best, best.Missing != nil
}

func (q Specification) matchFacts(p Path, config uuid.UUID, facts []Fact) (Match, bool) {
	m := Match{Assertions: []uuid.UUID{}, Missing: []string{}}
	if p.ID != uuid.Nil {
		m.PathID = &p.ID
	}
	if config != uuid.Nil {
		m.ConfigurationID = &config
	}
	for _, req := range q.Requirements {
		known, matched := false, false
		for _, f := range facts {
			if !q.inScope(f, req, p, config) {
				continue
			}
			if f.Status == Unknown && f.Outcome != "fail" {
				continue
			}
			known = true
			if f.Conflict || f.NeedsRetest || !req.accepts(f) || f.Outcome == "fail" || f.Outcome == "error" || f.Outcome == "inconclusive" {
				continue
			}
			if req.Comparator == "unsupported" && f.Status == ExplicitlyUnsupported || req.Comparator != Unknown && f.Status == Supported && req.matchesValue(f.Observation) {
				m.Assertions = append(m.Assertions, f.ID)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		if known || (!q.IncludeUnknown && req.Comparator != Unknown) {
			return Match{}, false
		}
		m.Missing = append(m.Missing, req.Property)
	}
	return m, true
}
func (q Requirement) matchesMode(v *VideoMode) bool {
	m := q.Mode
	if m.DepthBits != nil && v.DepthBits == nil || m.HDR != "" && v.HDR == "" || m.Chroma != "" && v.Chroma == "" {
		return false
	}
	equal := m.Width == v.Width && m.Height == v.Height && m.RefreshMHZ == v.RefreshMHZ && (m.DepthBits == nil || *m.DepthBits == *v.DepthBits) && (m.HDR == "" || m.HDR == v.HDR) && (m.Chroma == "" || m.Chroma == v.Chroma)
	return equal != (q.Comparator == "ne")
}

func (r Interval) contains(n int64) bool {
	return (n > r.Lower || n == r.Lower && r.LowerInclusive) && (n < r.Upper || n == r.Upper && r.UpperInclusive)
}

func (q Specification) inScope(f Fact, req Requirement, p Path, config uuid.UUID) bool {
	if !f.Current || f.Property != req.Property || f.PathID != nil && *f.PathID != p.ID || f.ConfigurationID != nil && *f.ConfigurationID != config {
		return false
	}
	if f.ChannelID != nil && len(q.Signals) > 0 && !slices.ContainsFunc(p.Channels, func(c Channel) bool {
		return c.ID != nil && *c.ID == *f.ChannelID && slices.Contains(q.Signals, c.Signal)
	}) {
		return false
	}
	if f.EndpointID != nil && *f.EndpointID != p.From && *f.EndpointID != p.To {
		return false
	}
	return true
}
