package cables

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func finderItem(from, to string) Candidate {
	a, b := uuid.New(), uuid.New()
	return Candidate{ID: uuid.New(), Profile: Profile{LengthMM: new(int64(1000)), Endpoints: []Endpoint{{ID: a, Connector: from, Termination: "plug"}, {ID: b, Connector: to, Termination: "plug"}}, Paths: []Path{{ID: uuid.New(), From: a, To: b, Direction: fixtureForward, Kind: "direct", Protocols: []string{"USB"}}}}}
}
func TestFinderChain(t *testing.T) {
	c := Registry()
	a := finderItem("usb.a", "usb.c")
	a.Profile.Endpoints[1].Termination = fixtureReceptacle
	b := finderItem("usb.c", "usb.b")
	q := Finder{Source: Socket{Connector: "usb.a", Termination: fixtureReceptacle}, Destination: Socket{Connector: "usb.b", Termination: fixtureReceptacle}, Protocol: "USB", MinimumMM: 1800}
	items := []Candidate{a, b}
	require.Empty(t, q.Find(c, items).Routes)
	q.Intermediates = 1
	routes := q.Find(c, items).Routes
	require.Len(t, routes, 1)
	require.Equal(t, a.ID, routes[0].Segments[0].ID)
	require.Equal(t, b.ID, routes[0].Segments[1].ID)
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
	items[1].Facts[0].NumberValue = new(int64(999))
	require.Empty(t, q.Find(c, items).Routes)
}
func TestFinderSpecificFit(t *testing.T) {
	c := Registry()
	lead := finderItem("usb.c", "dc.barrel")
	lead.Profile.Endpoints[1].Subtype = "5.5x2.1"
	q := Finder{Source: Socket{Connector: "usb.c", Termination: fixtureReceptacle}, Destination: Socket{Connector: "dc.barrel", Termination: fixtureReceptacle, Subtype: "5.5x2.1", Polarity: "positive"}}
	require.Empty(t, q.Find(c, []Candidate{lead}).Routes)
	q.IncludeUnknown = true
	result := q.Find(c, []Candidate{lead})
	require.Len(t, result.Routes, 1)
	require.Equal(t, Unknown, result.Routes[0].Confidence)
	lead.Facts = []Fact{{Reading: Reading{Observation: Observation{Property: "power.polarity", KeyValue: new("negative"), Status: Supported, Source: "manufacturer", Outcome: "not_attempted"}}, Assessment: Assessment{Current: true}}}
	require.Empty(t, q.Find(c, []Candidate{lead}).Routes)
	puck := finderItem("usb.c", "apple.watch")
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
	a := finderItem("usb.a", "usb.c")
	a.Profile.Endpoints[1].Termination = fixtureReceptacle
	b := finderItem("usb.c", "usb.b")
	q := Finder{Source: Socket{Connector: "usb.a", Termination: fixtureReceptacle}, Destination: Socket{Connector: "usb.b", Termination: fixtureReceptacle}, Intermediates: 1, InputMV: new(int64(12000)), OutputMV: new(int64(5000))}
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
