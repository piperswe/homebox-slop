package cables

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOnePathAndConfiguration(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	x, y := uuid.New(), uuid.New()
	left, right := uuid.New(), uuid.New()
	profile := Profile{Endpoints: []Endpoint{{ID: a, Connector: "usb.a"}, {ID: b, Connector: "usb.c"}, {ID: c, Connector: "hdmi.a"}}, Paths: []Path{{ID: x, From: a, To: b, Direction: "forward"}, {ID: y, From: a, To: c, Direction: "forward"}}, Configurations: []Configuration{{ID: left}, {ID: right}}}
	spec := Specification{From: EndFilter{Connector: "usb.c"}, To: EndFilter{Connector: "hdmi.a"}}
	_, ok := spec.MatchProfile(profile, nil)
	require.False(t, ok)
	spec.To.Connector = "usb.a"
	_, ok = spec.MatchProfile(profile, nil)
	require.True(t, ok)
	spec.Directional = true
	_, ok = spec.MatchProfile(profile, nil)
	require.False(t, ok)
	spec.From, spec.To = spec.To, spec.From
	spec.Requirements = []Requirement{{Property: "power.sustained", Evidence: Verified, Comparator: "gte", Unit: "mW", NumberValue: new(int64(50000))}, {Property: "data.payload", Evidence: Verified, Comparator: "gte", Unit: "bit/s", NumberValue: new(int64(8000000000))}}
	facts := []Fact{}
	for _, q := range spec.Requirements {
		require.True(t, q.Valid(Registry()))
		facts = append(facts, Fact{Reading: Reading{ID: uuid.New(), Observation: Observation{Scope: Scope{ConfigurationID: &left, PathID: &x}, Status: "supported", Property: q.Property, Unit: q.Unit, NumberValue: q.NumberValue}}, Assessment: Assessment{Current: true, Verified: true}})
	}
	facts[1].ConfigurationID = &right
	_, ok = spec.MatchProfile(profile, facts)
	require.False(t, ok)
	facts[1].ConfigurationID = &left
	facts[1].PathID = &y
	_, ok = spec.MatchProfile(profile, facts)
	require.False(t, ok)
	facts[1].PathID = &x
	match, ok := spec.MatchProfile(profile, facts)
	require.True(t, ok)
	require.Equal(t, left, *match.ConfigurationID)
	require.Equal(t, x, *match.PathID)
	first, second := uuid.New(), uuid.New()
	profile.Paths[0].Channels = []Channel{{ID: &first, Signal: "data"}, {ID: &second, Signal: "power"}}
	spec.Signals = []string{"data"}
	facts[1].ChannelID = &second
	_, ok = spec.MatchProfile(profile, facts)
	require.False(t, ok)
	facts[1].ChannelID = &first
	_, ok = spec.MatchProfile(profile, facts)
	require.True(t, ok)
	facts[1].ChannelID = nil
	spec.Signals = nil
	facts[1].Verified = false
	facts[1].Source = Marker
	spec.IncludeUnknown = true
	match, ok = spec.MatchProfile(profile, facts)
	require.True(t, ok)
	require.Equal(t, right, *match.ConfigurationID)
	require.Len(t, match.Missing, 2)
	profile.Configurations = profile.Configurations[:1]
	_, ok = spec.MatchProfile(profile, facts)
	require.False(t, ok)
	match, ok = spec.MatchProfile(profile, facts[:1])
	require.True(t, ok)
	require.Equal(t, []string{"data.payload"}, match.Missing)
}

func TestExactModeAndRange(t *testing.T) {
	q := Requirement{Property: "display.mode", Evidence: Verified, Comparator: "eq", Mode: &VideoMode{Width: 3840, Height: 2160, RefreshMHZ: 120000, HDR: "HDR10", DepthBits: new(int64(10))}}
	require.True(t, q.Valid(Registry()))
	for _, mode := range []VideoMode{{Width: 3840, Height: 2160, RefreshMHZ: 60000, HDR: "HDR10", DepthBits: new(int64(10))}, {Width: 1920, Height: 1080, RefreshMHZ: 120000, HDR: "HDR10", DepthBits: new(int64(10))}} {
		require.False(t, q.matchesValue(Observation{Property: q.Property, Mode: &mode}))
	}
	require.True(t, q.matchesValue(Observation{Property: q.Property, Mode: q.Mode}))
	q = Requirement{Property: "power.input", Evidence: Claimed, Unit: "mV", Comparator: "contains", NumberValue: new(int64(12000))}
	require.True(t, q.Valid(Registry()))
	o := Observation{Property: q.Property, Unit: q.Unit, Range: &Interval{Lower: 9000, Upper: 12000}}
	require.False(t, q.matchesValue(o))
	o.Range.UpperInclusive = true
	require.True(t, q.matchesValue(o))
}

func TestPhysicalAbsenceSearch(t *testing.T) {
	reading := Reading{Setup: "Bench continuity tester", Observation: Observation{Source: "continuity", Property: "electrical.continuity", Outcome: "pass", Status: "explicitly_unsupported"}}
	matches := func(evidence string) bool {
		fact := Fact{Reading: reading, Assessment: Assess([]Reading{reading})[0]}
		require.False(t, fact.Verified)
		spec := Specification{Requirements: []Requirement{{Property: reading.Property, Evidence: evidence, Comparator: "unsupported"}}}
		_, ok := spec.matchFacts(Path{}, uuid.Nil, []Fact{fact})
		return ok
	}
	require.True(t, matches(AnyEvidence))
	require.True(t, matches(Verified))
	require.False(t, matches(Claimed))
	reading.Setup = ""
	require.False(t, matches(AnyEvidence))
	reading.Setup = "Bench continuity tester"
	reading.Outcome = "fail"
	require.False(t, matches(AnyEvidence))
	reading.Status = Supported
	require.False(t, matches(Verified))
}
