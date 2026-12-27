package cables

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDeclarationIsNotPerformance(t *testing.T) {
	o := Observation{Property: "power.rating", Source: "marker", Status: "supported", Outcome: "pass", Unit: "mW", NumberValue: new(int64(240000))}
	p := Property{Key: "power.rating", Unit: "mW", Kind: Number}
	require.True(t, o.Valid(p))
	require.False(t, Assess([]Reading{{Observation: o, Setup: "reader"}})[0].Verified)
	o.Property, p.Key = "power.sustained", "power.sustained"
	require.False(t, o.Valid(p))
	o.Source = "load"
	require.True(t, o.Valid(p))
	o.Unit = "W"
	require.False(t, o.Valid(p))
	o.Unit = "mW"
	o.BoolValue = new(true)
	require.False(t, o.Valid(p))
}

func TestComparableRetest(t *testing.T) {
	pass := Reading{Observation: Observation{Source: "throughput", Property: "data.payload", NumberValue: new(int64(8000000000)), Status: "supported", Outcome: "pass"}, Setup: "A to B", ObservedAt: time.Unix(1, 0)}
	fail := pass
	fail.Outcome = "fail"
	fail.ObservedAt = time.Unix(2, 0)
	claim := pass
	claim.Source = "manufacturer"
	claim.ObservedAt = time.Unix(3, 0)
	summary := Assess([]Reading{pass, fail, claim})
	require.False(t, summary[0].Current)
	require.True(t, summary[1].NeedsRetest)
	require.True(t, summary[1].Conflict)
	require.False(t, summary[2].Verified)
	retest := pass
	retest.ObservedAt = time.Unix(4, 0)
	summary = Assess([]Reading{retest, fail, pass})
	require.True(t, summary[0].Verified)
	require.False(t, summary[1].Current)
	retest.Setup = "B to A"
	summary = Assess([]Reading{fail, retest})
	require.True(t, summary[1].Conflict)
	require.False(t, summary[1].Verified)
	retest.ConfigurationID = new(uuid.New())
	require.True(t, Assess([]Reading{fail, retest})[1].Verified)
	fail.Corrected = true
	require.True(t, Assess([]Reading{fail, pass})[1].Verified)
}

func TestBooleanRetest(t *testing.T) {
	pass := Reading{Observation: Observation{Source: "continuity", Property: "electrical.continuity", BoolValue: new(true), Outcome: "pass", Status: "supported"}, ObservedAt: time.Unix(1, 0), Setup: "bench"}
	fail := pass
	fail.BoolValue = new(false)
	fail.Outcome = "fail"
	fail.ObservedAt = time.Unix(2, 0)
	results := Assess([]Reading{pass, fail})
	require.False(t, results[0].Current)
	require.False(t, results[0].Verified)
	require.True(t, results[1].NeedsRetest)
	require.True(t, results[1].Conflict)
	fail.Setup = "other bench"
	results = Assess([]Reading{pass, fail})
	require.True(t, results[0].Conflict)
	require.False(t, results[0].Verified)
	fail.Outcome = "pass"
	results = Assess([]Reading{pass, fail})
	require.True(t, results[0].Conflict)
	require.False(t, results[1].Verified)
}
