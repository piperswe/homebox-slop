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
