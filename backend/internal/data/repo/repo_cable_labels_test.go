package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
)

func TestCableLabelEvidence(t *testing.T) {
	claim := CableResult{Reading: cables.Reading{Observation: cables.Observation{Property: "power.rating", Status: cables.Supported, Source: "manufacturer", Unit: "mW", NumberValue: new(int64(100000))}}, Assessment: cables.Assessment{Current: true}}
	verified := claim
	verified.Source = "load"
	verified.RunID = new(uuid.New())
	verified.Verified = true
	verified.NumberValue = new(int64(60000))
	verified.Outcome = "pass"
	out := map[string]string{}
	addLabelEvidence(out, []CableResult{claim, verified})
	require.Equal(t, "verified 60 W, claimed 100 W", out["cable_power"])
	require.Empty(t, out["cable_data_rate"])
	verified.NeedsRetest = true
	out = map[string]string{}
	addLabelEvidence(out, []CableResult{claim, verified})
	require.Equal(t, "claimed 100 W", out["cable_power"])
	require.Empty(t, out["cable_verified_power"])
	require.Equal(t, "Check evidence", out["cable_test_status"])
}

func TestCableLabelScopeAndUnits(t *testing.T) {
	id := uuid.New()
	out := profileFields(cables.Profile{
		Configurations: []cables.Configuration{{ID: id, Label: "Phone"}, {ID: uuid.New(), Label: "Watch"}},
		Paths:          []cables.Path{{ConfigurationID: &id, Channels: []cables.Channel{{Signal: "power"}}}},
	}, cables.Catalog{})
	require.Equal(t, "Base · options Phone / Watch", out["cable_configuration"])
	require.Empty(t, out["cable_channels"])
	rate := CableResult{Reading: cables.Reading{Observation: cables.Observation{Property: "data.negotiated", Status: cables.Supported, Unit: "bit/s", NumberValue: new(int64(10000000000)), Outcome: "pass"}}, Assessment: cables.Assessment{Current: true, Verified: true}}
	scoped := rate
	scoped.ConfigurationID = &id
	unfamiliar := rate
	unfamiliar.Property = "custom.packet_loss"
	addLabelEvidence(out, []CableResult{scoped, unfamiliar})
	require.Empty(t, out["cable_verified_data_rate"])
	older := rate
	older.NumberValue = new(int64(40000000000))
	addLabelEvidence(out, []CableResult{rate, older})
	require.Equal(t, "verified 10 Gbit/s negotiated", out["cable_data_rate"])
}
