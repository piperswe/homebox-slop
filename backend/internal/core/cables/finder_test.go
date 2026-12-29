package cables

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const fixtureUSBA = "usb.a"
const finderUSBC = "usb.c"

func finderItem(from, to string) Candidate {
	a, b := uuid.New(), uuid.New()
	return Candidate{ID: uuid.New(), Profile: Profile{LengthMM: new(int64(1000)), Endpoints: []Endpoint{{ID: a, Connector: from, Termination: "plug"}, {ID: b, Connector: to, Termination: "plug"}}, Paths: []Path{{ID: uuid.New(), From: a, To: b, Direction: fixtureForward, Kind: "direct", Protocols: []string{"USB"}}}}}
}
func TestFinderChain(t *testing.T) {
	c := Registry()
	a := finderItem(fixtureUSBA, finderUSBC)
	a.Profile.Endpoints[1].Termination = fixtureReceptacle
	b := finderItem(finderUSBC, "usb.b")
	q := Finder{Source: Socket{Connector: fixtureUSBA, Termination: fixtureReceptacle}, Destination: Socket{Connector: "usb.b", Termination: fixtureReceptacle}, Protocol: "USB", MinimumMM: 1800}
	items := []Candidate{a, b}
	require.Empty(t, q.Find(c, items).Routes)
	q.Intermediates = 1
	routes := q.Find(c, items).Routes
	require.Len(t, routes, 1)
	require.Equal(t, a.ID, routes[0].Segments[0].ID)
	require.Equal(t, b.ID, routes[0].Segments[1].ID)
	// A16: the requested item may be an intermediate, but alternatives alone never qualify.
	q.RequiredItemID = &b.ID
	require.Len(t, q.Find(c, items).Routes, 1)
	q.RequiredItemID = new(uuid.New())
	require.Empty(t, q.Find(c, items).Routes)
	q.RequiredItemID = nil
	items[1].ID = a.ID
	require.Empty(t, q.Find(c, items).Routes)
	items[1] = b
	b.Profile.Paths[0].Direction = "reverse"
	require.Empty(t, q.Find(c, items).Routes)
	b.Profile.Paths[0].Direction = fixtureForward
	q.Requirements = []Requirement{{Property: fixturePayload, Unit: BitsPerSecond, Comparator: "gte", Evidence: Verified, NumberValue: new(int64(1000))}}
	fact := Fact{Assessment: Assessment{Current: true, Verified: true}, Reading: Reading{ID: uuid.New(), Observation: Observation{Property: fixturePayload, Unit: BitsPerSecond, NumberValue: new(int64(2000)), Status: Supported, Outcome: "pass", Source: "throughput"}}}
	items[0].Facts = []Fact{fact}
	require.Empty(t, q.Find(c, items).Routes)
	items[1].Facts = []Fact{fact}
	require.Len(t, q.Find(c, items).Routes, 1)
	items[0].Facts = nil
	require.Empty(t, q.Find(c, items).Routes)
	q.IncludeUnknown = true
	partial := q.Find(c, items).Routes
	require.Len(t, partial, 1)
	require.Equal(t, Unknown, partial[0].Confidence)
	require.Contains(t, partial[0].Reasons, fixturePayload)
	items[1].Facts[0].NumberValue = new(int64(999))
	require.Empty(t, q.Find(c, items).Routes)
	items[0].Facts = []Fact{fact}
	q.IncludeUnknown = false
	require.Empty(t, q.Find(c, items).Routes)
}
func TestFinderSpecificFit(t *testing.T) {
	c := Registry()
	lead := finderItem(finderUSBC, "dc.barrel")
	lead.Profile.Endpoints[1].Subtype = "5.5x2.1"
	q := Finder{Source: Socket{Connector: finderUSBC, Termination: fixtureReceptacle}, Destination: Socket{Connector: "dc.barrel", Termination: fixtureReceptacle, Subtype: "5.5x2.1", Polarity: "positive"}}
	require.Empty(t, q.Find(c, []Candidate{lead}).Routes)
	q.IncludeUnknown = true
	result := q.Find(c, []Candidate{lead})
	require.Len(t, result.Routes, 1)
	require.Equal(t, Unknown, result.Routes[0].Confidence)
	lead.Facts = []Fact{{Reading: Reading{Observation: Observation{Property: "power.polarity", KeyValue: new("negative"), Status: Supported, Source: "manufacturer", Outcome: "not_attempted"}}, Assessment: Assessment{Current: true}}}
	require.Empty(t, q.Find(c, []Candidate{lead}).Routes)
	for _, outcome := range []string{"error", "inconclusive"} {
		lead.Facts[0].Outcome = outcome
		for _, value := range []string{"positive", "negative"} {
			lead.Facts[0].KeyValue = &value
			q.IncludeUnknown = false
			require.Empty(t, q.Find(c, []Candidate{lead}).Routes)
			q.IncludeUnknown = true
			routes := q.Find(c, []Candidate{lead}).Routes
			require.Len(t, routes, 1)
			require.Equal(t, Unknown, routes[0].Confidence)
		}
	}
	puck := finderItem(finderUSBC, "apple.watch")
	host := uuid.New()
	puck.Profile.Endpoints[1].HostID = &host
	puck.Profile.Endpoints[1].Termination = Contactless
	puck.Profile.Paths[0].Kind = Contactless
	q.Destination = Socket{Connector: "apple.watch", Termination: Contactless, DeviceID: &host}
	require.Len(t, q.Find(c, []Candidate{puck}).Routes, 1)
	q.Protocol = "USB"
	require.Empty(t, q.Find(c, []Candidate{puck}).Routes)
	q.Protocol = ""
	q.Destination.DeviceID = new(uuid.New())
	require.Empty(t, q.Find(c, []Candidate{puck}).Routes)
}

const (
	fixtureForward    = "forward"
	fixtureReceptacle = "receptacle"
	fixturePayload    = "data.payload"
)

func TestFinderConverterChain(t *testing.T) {
	c := Registry()
	a := finderItem(fixtureUSBA, finderUSBC)
	a.Profile.Endpoints[1].Termination = fixtureReceptacle
	b := finderItem(finderUSBC, "usb.b")
	q := Finder{Source: Socket{Connector: fixtureUSBA, Termination: fixtureReceptacle}, Destination: Socket{Connector: "usb.b", Termination: fixtureReceptacle}, Intermediates: 1, InputMV: new(int64(12000)), OutputMV: new(int64(5000))}
	a.Profile.Paths[0].Kind = "conversion"
	a.Profile.Paths[0].Converter = &Converter{InputMinMV: new(int64(11000)), InputMaxMV: new(int64(14000)), OutputMV: new(int64(9000))}
	b.Profile.Paths[0].Kind = "conversion"
	b.Profile.Paths[0].Converter = &Converter{InputMinMV: new(int64(8000)), InputMaxMV: new(int64(10000)), OutputMV: new(int64(5000))}
	items := []Candidate{a, b}
	require.Len(t, q.Find(c, items).Routes, 1)
	b.Profile.Paths[0].Converter.InputMinMV = new(int64(9500))
	require.Empty(t, q.Find(c, items).Routes)
	b.Profile.Paths[0].Converter.InputMinMV = new(int64(8000))
	b.Profile.Paths[0].Protocols = []string{"HDMI"}
	require.Empty(t, q.Find(c, items).Routes)
}

func TestFinderReservesPhysicalTipsAcrossChain(t *testing.T) {
	a := finderItem(fixtureUSBA, finderUSBC)
	a.Profile.Endpoints[1].Termination = fixtureReceptacle
	b := finderItem(finderUSBC, "usb.b")
	tip := uuid.New()
	configure := func(c *Candidate, id uuid.UUID) {
		cfg := Configuration{ID: uuid.New(), Label: "Phone kit", Tips: []Tip{{ItemID: &id, InterfaceID: uuid.New(), Snapshot: "Phone tip"}}}
		c.Profile.Configurations = []Configuration{cfg}
		c.Profile.Paths[0].ConfigurationID = &cfg.ID
	}
	configure(&a, tip)
	configure(&b, tip)
	q := Finder{Source: Socket{Connector: fixtureUSBA, Termination: fixtureReceptacle}, Destination: Socket{Connector: "usb.b", Termination: fixtureReceptacle}, Protocol: "USB", Intermediates: 1}
	find := func() []Proposal { return q.Find(Registry(), []Candidate{a, b}).Routes }
	require.Empty(t, find())
	configure(&b, a.ID)
	require.Empty(t, find())
	configure(&b, uuid.New())
	routes := find()
	require.Len(t, routes, 1)
	selected := routes[0].Segments[0].Configuration
	require.NotNil(t, selected)
	require.Equal(t, tip, *selected.Tips[0].ItemID)
	require.Equal(t, "Phone tip", selected.Tips[0].Snapshot)
	q.Destination.DeviceID = &tip
	require.Empty(t, find())
}

func TestFinderRejectsKnownMismatchEvenWhenOtherFactsMissing(t *testing.T) {
	end := Endpoint{Connector: finderUSBC, Termination: "plug", HostID: new(uuid.New())}
	ok, _ := mate(Socket{Connector: fixtureUSBA, Termination: fixtureReceptacle}, end, nil)
	require.False(t, ok)
	end.Subtype = "recessed"
	ok, _ = mate(Socket{Connector: finderUSBC, Termination: "plug"}, end, nil)
	require.False(t, ok)
	q := Finder{InputMV: new(int64(24000)), OutputMV: new(int64(5000))}
	converter := &Converter{InputMaxMV: new(int64(12000))}
	chain := []leg{{path: Path{Kind: "conversion", Converter: converter}}}
	ok, _ = q.checkConversion(chain)
	require.False(t, ok)
	q.InputMV = nil
	converter.OutputMV = new(int64(9000))
	ok, _ = q.checkConversion(chain)
	require.False(t, ok)
	converter.OutputMV = q.OutputMV
	ok, reason := q.checkConversion(chain)
	require.True(t, ok)
	require.NotEmpty(t, reason)
}

func TestFinderPortLimits(t *testing.T) {
	c := Registry()
	lead := finderItem(finderUSBC, finderUSBC)
	q := Finder{Source: Socket{Connector: finderUSBC, Termination: fixtureReceptacle}, Destination: Socket{Connector: finderUSBC, Termination: fixtureReceptacle}, Protocol: "USB", IncludeUnknown: true}
	q.Source.Claims = []Observation{{Property: "usb.rate", Status: Supported, Unit: BitsPerSecond, NumberValue: new(int64(480000000))}}
	q.Requirements = []Requirement{{Property: fixturePayload, Comparator: "gte", Evidence: Verified, NumberValue: new(int64(1000000000)), Unit: BitsPerSecond}}
	find := func() []Proposal { return q.Find(c, []Candidate{lead}).Routes }
	require.Empty(t, find())
	q.Requirements[0].NumberValue = new(int64(480000000))
	require.Len(t, find(), 1)
	require.Equal(t, Unknown, find()[0].Confidence)
	q.IncludeUnknown = false
	require.Empty(t, find())
	q.Requirements = nil
	q.Destination.Claims = []Observation{{Property: voltageProperty, Unit: "mV", Status: Supported, NumberValue: new(int64(5000))}}
	q.InputMV = new(int64(9000))
	require.Empty(t, find())
	q.InputMV = new(int64(5000))
	require.Len(t, find(), 1)
	q.InputMV = new(int64(-1))
	require.False(t, q.Valid(c))
}

func TestFinderIntermediatePolarity(t *testing.T) {
	for _, connector := range []string{"dc.barrel", "magnetic.2pin"} {
		t.Run(connector, func(t *testing.T) {
			a, b := finderItem(fixtureUSBA, connector), finderItem(connector, finderUSBC)
			left, right := &a.Profile.Endpoints[1], &b.Profile.Endpoints[0]
			left.Termination = fixtureReceptacle
			left.Subtype, right.Subtype = "pair", "pair"
			positive, negative := "positive", "negative"
			polarity := func(id uuid.UUID, value string) Fact {
				return Fact{Reading: Reading{Observation: Observation{EndpointID: &id, Property: "power.polarity", KeyValue: &value, Status: Supported, Source: "manufacturer", Outcome: "not_attempted"}}, Assessment: Assessment{Current: true}}
			}
			a.Facts = []Fact{polarity(left.ID, positive), polarity(a.Profile.Endpoints[0].ID, negative)}
			b.Facts = []Fact{polarity(right.ID, positive)}
			q := Finder{Source: Socket{Connector: fixtureUSBA, Termination: fixtureReceptacle}, Destination: Socket{Connector: finderUSBC, Termination: fixtureReceptacle}, Intermediates: 1}
			routes := func() []Proposal { return q.Find(Registry(), []Candidate{a, b}).Routes }
			require.Len(t, routes(), 1)
			q.IncludeUnknown = true
			b.Facts[0].KeyValue = &negative
			require.Empty(t, routes())
			b.Facts[0].KeyValue = &positive
			a.Facts = a.Facts[1:]
			require.Empty(t, routes())
		})
	}
}
