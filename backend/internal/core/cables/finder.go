package cables

import (
	"slices"
	"strings"

	"github.com/google/uuid"
)

const Contactless = "contactless"
const BitsPerSecond = "bit/s"

// Socket describes the device side of a proposed connection.
type Socket struct {
	// Only populated from the saved device port by the repository.
	Claims      []Observation `json:"-"           swaggerignore:"true"`
	PortID      *uuid.UUID    `json:"portId"      extensions:"x-nullable"`
	Connector   string        `json:"connector"`
	Termination string        `json:"termination"`
	Subtype     string        `json:"subtype"`
	Role        string        `json:"role"`
	Polarity    string        `json:"polarity"`
	DeviceID    *uuid.UUID    `json:"deviceId"    extensions:"x-nullable"`
}
type Finder struct {
	RequiredItemID *uuid.UUID    `json:"requiredItemId,omitempty" extensions:"x-nullable,x-omitempty"`
	Source         Socket        `json:"source"`
	Destination    Socket        `json:"destination"`
	Protocol       string        `json:"protocol"`
	Signals        []string      `json:"signals"`
	Requirements   []Requirement `json:"requirements"`
	MinimumMM      int64         `json:"minimumMm"`
	Intermediates  int           `json:"intermediates"`
	IncludeUnknown bool          `json:"includeUnknown"`
	InputMV        *int64        `json:"inputMv"                  extensions:"x-nullable"`
	OutputMV       *int64        `json:"outputMv"                 extensions:"x-nullable"`
}
type Candidate struct {
	ID             uuid.UUID
	Name, Location string
	Profile        Profile
	Facts          []Fact
}
type Segment struct {
	Configuration *Configuration `json:"configuration" extensions:"x-nullable"`
	ID            uuid.UUID      `json:"id"`
	Name          string         `json:"name"`
	Location      string         `json:"location"`
	From          Endpoint       `json:"from"`
	To            Endpoint       `json:"to"`
	Match         Match          `json:"match"`
	LengthMM      *int64         `json:"lengthMm"      extensions:"x-nullable"`
}
type Proposal struct {
	Segments   []Segment `json:"segments"`
	Confidence string    `json:"confidence"`
	Reasons    []string  `json:"reasons"`
}
type Suggestions struct {
	Routes    []Proposal `json:"routes"`
	Truncated bool       `json:"truncated"`
}
type leg struct {
	facts []Fact
	Segment
	gaps     []string
	verified bool
	path     Path
}

func (q Finder) Valid(c Catalog) bool {
	if q.InputMV != nil && *q.InputMV <= 0 || q.OutputMV != nil && *q.OutputMV <= 0 {
		return false
	}
	if q.Intermediates < 0 || q.Intermediates > 2 || q.MinimumMM < 0 || len(q.Requirements) > 32 || len(q.Signals) > 64 || len(q.Protocol) > 255 {
		return false
	}
	for _, s := range []Socket{q.Source, q.Destination} {
		if !c.HasConnector(s.Connector) || !slices.Contains(c.Terminations, s.Termination) || !bounded(s.Subtype, s.Polarity) {
			return false
		}
	}
	for _, req := range q.Requirements {
		if !req.Valid(c) {
			return false
		}
	}
	return true
}

func roleFits(role string, source bool) bool {
	switch role {
	case "source", "output", "power_output", "host":
		return source
	case "sink", "input", "power_input", "device":
		return !source
	}
	return true
}

// mate returns a hard rejection for known mismatches and an explanation
// when connector geometry alone cannot establish fit.
func mate(port Socket, end Endpoint, mates map[string]string) (bool, string) {
	if end.HostID != nil && port.DeviceID != nil && *port.DeviceID != *end.HostID {
		return false, ""
	}
	if port.Subtype != "" && end.Subtype != "" && port.Subtype != end.Subtype {
		return false, ""
	}
	ok, gap := terminationFits(port, end, mates)
	if !ok {
		return false, ""
	}
	if port.Connector == Unknown || end.Connector == Unknown {
		return true, "Unknown connector"
	}
	if port.Connector != end.Connector && mates[port.Connector] != end.Connector && mates[end.Connector] != port.Connector {
		return false, ""
	}
	if end.HostID != nil && port.DeviceID == nil {
		return true, "Target device not specified"
	}
	if port.Subtype != end.Subtype {
		return true, "Unconfirmed keyed geometry"
	}
	return true, gap
}
func terminationFits(port Socket, end Endpoint, mates map[string]string) (bool, string) {
	if port.Termination == Unknown || end.Termination == Unknown {
		return true, "Unknown termination"
	}
	if port.Termination == Contactless || end.Termination == Contactless {
		if port.Termination != end.Termination {
			return false, ""
		}
		if end.HostID == nil {
			return true, "Receiver fit not established"
		}
		return true, ""
	}
	if (port.Termination != "plug" || end.Termination != "receptacle") && (port.Termination != "receptacle" || end.Termination != "plug") {
		if port.Termination == end.Termination && (end.Termination == "plug" || end.Termination == "receptacle") {
			return false, ""
		}
		return true, "Termination requires manual fit check"
	}
	if strings.HasPrefix(end.Connector, "network.") && end.HostID == nil {
		return true, "Module host acceptance unknown"
	}
	if end.Connector == "dc.barrel" || end.Connector == "magnetic.2pin" {
		if end.Subtype == "" {
			return true, "Dimensions or pinout unknown"
		}
		if port.Polarity == "" {
			return true, "Polarity unknown"
		}
		return true, ""
	}
	if mates[end.Connector] == "" && mates[port.Connector] == "" && end.HostID == nil {
		return true, "No confirmed mating rule"
	}
	return true, ""
}

func (q Finder) pathGaps(p Path, from, to Endpoint) ([]string, bool) {
	var gaps []string
	if !roleFits(from.Role, false) || !roleFits(to.Role, true) {
		return nil, false
	}
	if p.Direction == Unknown || p.Direction == "" {
		gaps = append(gaps, "Direction unknown")
	}
	if p.Kind == Unknown || p.Kind == "" {
		gaps = append(gaps, "Path type unknown")
	}
	if p.Kind == Contactless || to.Termination == Contactless || from.Termination == Contactless {
		if strings.Contains(strings.ToLower(q.Protocol), "usb") || slices.ContainsFunc(q.Requirements, func(r Requirement) bool { return r.Unit == BitsPerSecond }) {
			return nil, false
		}
		if p.Kind != Contactless {
			gaps = append(gaps, "Coupling not documented")
		}
	}
	if (strings.HasPrefix(from.Connector, "network.") || strings.HasPrefix(to.Connector, "network.")) && q.Protocol == "" {
		gaps = append(gaps, "Specify a module protocol")
	}
	if from.Connector != to.Connector && p.Kind == "direct" && len(p.Protocols) == 0 {
		gaps = append(gaps, "Protocol continuity unknown")
	}
	return gaps, true
}

func (q Finder) legs(c Candidate, limit int) []leg {
	ends := map[uuid.UUID]Endpoint{}
	for _, e := range c.Profile.Endpoints {
		ends[e.ID] = e
	}
	paths := c.Profile.Paths
	if len(paths) == 0 && len(c.Profile.Endpoints) == 2 {
		paths = []Path{{From: c.Profile.Endpoints[0].ID, To: c.Profile.Endpoints[1].ID}}
	}
	configs := c.Profile.Configurations
	if len(configs) == 0 {
		configs = []Configuration{{}}
	}
	spec := Specification{Protocol: q.Protocol, Signals: q.Signals, Requirements: q.Requirements, IncludeUnknown: q.IncludeUnknown}
	var out []leg
	for _, p := range paths {
		if !spec.matchesPath(p, ends[p.From], ends[p.To]) {
			continue
		}
		for _, cfg := range configs {
			if p.ConfigurationID != nil && *p.ConfigurationID != cfg.ID {
				continue
			}
			m, ok := spec.matchFacts(p, cfg.ID, c.Facts)
			if !ok {
				continue
			}
			verified := len(m.Assertions) > 0
			for _, id := range m.Assertions {
				if !slices.ContainsFunc(c.Facts, func(f Fact) bool { return f.ID == id && f.Verified }) {
					verified = false
				}
			}
			length := p.LengthMM
			if length == nil {
				length = c.Profile.LengthMM
			}
			var selected *Configuration
			if cfg.ID != uuid.Nil {
				selected = &cfg
			}
			for _, reverse := range []bool{false, true} {
				if reverse && p.Converter != nil && p.Direction != "reverse" {
					continue
				}
				if reverse && p.Direction == "forward" || !reverse && p.Direction == "reverse" {
					continue
				}
				a, b := ends[p.From], ends[p.To]
				if reverse {
					a, b = b, a
				}
				gaps, ok := q.pathGaps(p, a, b)
				if !ok {
					continue
				}
				out = append(out, leg{facts: c.Facts, Segment: Segment{Configuration: selected, ID: c.ID, Name: c.Name, Location: c.Location, From: a, To: b, Match: m, LengthMM: length}, gaps: append(gaps, m.Missing...), verified: verified, path: p})
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	return out
}

func (l leg) fits(port Socket, end Endpoint, mates map[string]string) (bool, string) {
	ok, gap := mate(port, end, mates)
	if !ok || end.Connector != "dc.barrel" && end.Connector != "magnetic.2pin" {
		return ok, gap
	}
	value, consistent := l.polarity(end)
	if !consistent || port.Polarity != "" && value != "" && port.Polarity != value {
		return false, ""
	}
	if value == "" {
		return true, "Cable polarity unknown"
	}
	return true, gap
}

// polarity returns an empty value for missing evidence and false for contradictory values.
func (l leg) polarity(end Endpoint) (string, bool) {
	var value string
	for _, f := range l.facts {
		if !f.Current || f.Property != "power.polarity" || f.KeyValue == nil || f.Status != Supported || f.Conflict || f.NeedsRetest || f.Outcome == "fail" || f.Outcome == "error" || f.Outcome == "inconclusive" {
			continue
		}
		if f.EndpointID != nil && *f.EndpointID != end.ID || f.PathID != nil && (l.Match.PathID == nil || *l.Match.PathID != *f.PathID) || f.ConfigurationID != nil && (l.Match.ConfigurationID == nil || *l.Match.ConfigurationID != *f.ConfigurationID) {
			continue
		}
		if value != "" && value != *f.KeyValue {
			return "", false
		}
		value = *f.KeyValue
	}
	return value, true
}

func (l leg) outputSocket() Socket {
	s := Socket{Connector: l.To.Connector, Termination: l.To.Termination, Subtype: l.To.Subtype}
	if s.Connector == "dc.barrel" || s.Connector == "magnetic.2pin" {
		s.Polarity, _ = l.polarity(l.To)
	}
	return s
}

func (q Finder) finish(chain []leg, gaps []string, matched bool) (Proposal, bool) {
	if q.RequiredItemID != nil && !slices.ContainsFunc(chain, func(l leg) bool { return l.ID == *q.RequiredItemID }) {
		return Proposal{}, false
	}
	var total int64
	allKnown := true
	result := Proposal{Confidence: Claimed, Reasons: slices.Clone(gaps)}
	for _, part := range chain {
		result.Segments = append(result.Segments, part.Segment)
		if part.LengthMM == nil {
			allKnown = false
		} else {
			total += *part.LengthMM
		}
	}
	if total < q.MinimumMM {
		if allKnown {
			return Proposal{}, false
		}
		result.Reasons = append(result.Reasons, "Length unknown")
	}
	if !sharedProtocol(chain) {
		return Proposal{}, false
	}
	ok, reason := q.checkConversion(chain)
	if reason != "" {
		result.Reasons = append(result.Reasons, reason)
	}
	if !ok {
		return Proposal{}, false
	}
	switch {
	case len(result.Reasons) > 0:
		if !q.IncludeUnknown {
			return Proposal{}, false
		}
		result.Confidence = Unknown
	case matched:
		result.Confidence = Verified
		result.Reasons = []string{"Requested capabilities verified on each selected path"}
	default:
		result.Reasons = []string{"Documented connector and path match"}
	}
	return result, true
}

// Find checks direct paths before spending a bounded work budget on chains.
// A chain never borrows a requirement from another leg or reuses an item.
func (q Finder) Find(c Catalog, items []Candidate) Suggestions {
	out := Suggestions{Routes: []Proposal{}}
	if !q.Valid(c) || !q.acceptsPorts() || !roleFits(q.Source.Role, true) || !roleFits(q.Destination.Role, false) {
		return out
	}
	mates := map[string]string{}
	for _, v := range c.Connectors {
		mates[v.Key] = v.Mate
	}
	var legs []leg
	for _, item := range items {
		legs = append(legs, q.legs(item, 2048-len(legs))...)
		if len(legs) >= 2048 {
			out.Truncated = true
			break
		}
	}
	budget := 50000
	var visit func(Socket, []leg, []string, bool, int)
	visit = func(socket Socket, chain []leg, gaps []string, verified bool, left int) {
		for _, l := range legs {
			if budget <= 0 || len(out.Routes) >= 100 {
				out.Truncated = true
				return
			}
			budget--
			if !q.available(chain, l) {
				continue
			}
			ok, reason := l.fits(socket, l.From, mates)
			if !ok || len(chain) > 0 && reason != "" {
				continue
			}
			missing := append(slices.Clone(gaps), l.gaps...)
			if reason != "" {
				missing = append(missing, reason)
			}
			next := append(slices.Clone(chain), l)
			if left > 1 {
				if (q.IncludeUnknown || len(missing) == 0) && l.To.HostID == nil {
					visit(l.outputSocket(), next, missing, verified && l.verified, left-1)
				}
				continue
			}
			ok, reason = l.fits(q.Destination, l.To, mates)
			if !ok {
				continue
			}
			if reason != "" {
				missing = append(missing, reason)
			}
			if proposal, ok := q.finish(next, missing, verified && l.verified); ok {
				out.Routes = append(out.Routes, proposal)
			}
		}
	}
	for n := 1; n <= q.Intermediates+1; n++ {
		visit(q.Source, nil, nil, true, n)
	}
	return out
}

// Without a requested protocol, require an explicit common protocol across
// every segment. Pairwise overlap alone does not establish an end-to-end path.
func sharedProtocol(chain []leg) bool {
	if len(chain) == 1 {
		return true
	}
	for _, protocol := range chain[0].path.Protocols {
		if strings.TrimSpace(protocol) == "" {
			continue
		}
		common := true
		for _, part := range chain[1:] {
			if !slices.ContainsFunc(part.path.Protocols, func(v string) bool { return strings.EqualFold(protocol, v) }) {
				common = false
				break
			}
		}
		if common {
			return true
		}
	}
	return false
}

func (q Finder) checkConversion(chain []leg) (bool, string) {
	voltage := q.InputMV
	gap := ""
	for _, part := range chain {
		if part.path.Kind != "conversion" {
			continue
		}
		v := part.path.Converter
		if v == nil {
			v = &Converter{}
		}
		if voltage != nil && (v.InputMinMV != nil && *voltage < *v.InputMinMV || v.InputMaxMV != nil && *voltage > *v.InputMaxMV) {
			return false, ""
		}
		if voltage == nil || v.InputMinMV == nil || v.InputMaxMV == nil || v.OutputMV == nil {
			gap = "Converter limits or operating conditions unknown"
		}
		voltage = v.OutputMV
	}
	if !q.Destination.acceptsVoltage(voltage) {
		return false, ""
	}
	if q.OutputMV != nil {
		if voltage == nil {
			return true, "Output voltage unknown"
		}
		if *q.OutputMV != *voltage {
			return false, ""
		}
	}
	return true, gap
}

// A physical unit can appear once, including as a tip or a device at either end.
func (q Finder) available(chain []leg, next leg) bool {
	used := map[uuid.UUID]bool{}
	for _, device := range []*uuid.UUID{q.Source.DeviceID, q.Destination.DeviceID} {
		if device != nil {
			used[*device] = true
		}
	}
	reserve := func(l leg) bool {
		if used[l.ID] {
			return false
		}
		used[l.ID] = true
		if l.Configuration != nil {
			for _, tip := range l.Configuration.Tips {
				if tip.ItemID == nil || used[*tip.ItemID] {
					return false
				}
				used[*tip.ItemID] = true
			}
		}
		return true
	}
	for _, l := range chain {
		if !reserve(l) {
			return false
		}
	}
	return reserve(next)
}

// A documented upper bound can rule out a route. It never provides positive
// evidence for a cable, which still has to satisfy each requirement itself.
func (q Finder) acceptsPorts() bool {
	if !q.Source.acceptsVoltage(q.InputMV) || !q.Destination.acceptsVoltage(q.OutputMV) {
		return false
	}
	for _, socket := range []Socket{q.Source, q.Destination} {
		for _, req := range q.Requirements {
			if req.Comparator == Unknown || req.Comparator == "unsupported" {
				continue
			}
			for _, claim := range socket.Claims {
				if portRulesOut(claim, req, q.Protocol) {
					return false
				}
			}
		}
	}
	return true
}

func (s Socket) acceptsVoltage(mv *int64) bool {
	if mv == nil {
		return true
	}
	for _, o := range s.Claims {
		if o.Status != Supported {
			continue
		}
		if o.Property == "power.input" && o.Range != nil && !o.Range.contains(*mv) {
			return false
		}
		if o.Property == voltageProperty && o.NumberValue != nil && *o.NumberValue < *mv {
			return false
		}
	}
	return true
}

func portRulesOut(o Observation, r Requirement, protocol string) bool {
	if o.Status == ExplicitlyUnsupported && o.Property == r.Property {
		if o.Mode != nil {
			return r.matchesValue(o)
		}
		return o.NumberValue == nil && o.KeyValue == nil && o.BoolValue == nil && len(o.Members) == 0 && o.Range == nil
	}
	if o.Status != Supported {
		return false
	}
	if r.BoolValue != nil && o.BoolValue != nil && o.Property == r.Property {
		return !r.matchesValue(o)
	}
	if r.NumberValue == nil || o.NumberValue == nil || o.Unit != r.Unit {
		return false
	}
	switch o.Property {
	case "power.rating":
		if r.Property != "power.rating" && r.Property != "power.sustained" {
			return false
		}
	case "usb.rate":
		usbTransfer := strings.HasPrefix(strings.ToLower(protocol), "usb") && (r.Property == "data.negotiated" || r.Property == "data.payload")
		if r.Property != "usb.rate" && !usbTransfer {
			return false
		}
	case currentProperty, voltageProperty, "ethernet.link":
		if r.Property != o.Property {
			return false
		}
	default:
		return false
	}
	switch r.Comparator {
	case "gt":
		return *o.NumberValue <= *r.NumberValue
	case "gte", "eq":
		return *o.NumberValue < *r.NumberValue
	}
	return false
}
