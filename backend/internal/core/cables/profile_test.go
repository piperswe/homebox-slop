package cables

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestTopology(t *testing.T) {
	registry := Registry()
	a, b := uuid.New(), uuid.New()
	p := Profile{Kind: "contactless_charging_lead", LengthEvidence: Unknown, Endpoints: []Endpoint{
		{ID: a, Label: "A", Connector: "usb.c", Termination: "plug", Role: "input"},
		{ID: b, Label: "B", Connector: "apple.watch", Termination: "contactless", Role: "output"},
	}, Paths: []Path{{ID: uuid.New(), From: a, To: b, Kind: "contactless", Direction: "forward"}}}
	require.NoError(t, p.Validate(registry))
	p.Endpoints[1].Termination = "plug"
	require.ErrorIs(t, p.Validate(registry), ErrInvalid)
	p.Endpoints[1].Termination = "contactless"
	p.Paths[0].To = uuid.New()
	require.ErrorIs(t, p.Validate(registry), ErrInvalid)
	p.Kind = Spool
	require.ErrorIs(t, p.Validate(registry), ErrInvalid)
	p.Paths = nil
	p.Endpoints = nil
	require.NoError(t, p.Validate(registry))
	p.LengthMM = new(int64(-1))
	require.ErrorIs(t, p.Validate(registry), ErrInvalid)
}

func TestRegistry(t *testing.T) {
	catalog := Registry()
	keys := map[string]bool{}
	for _, c := range catalog.Connectors {
		require.NotEmpty(t, c.Key)
		require.False(t, keys[c.Key], c.Key)
		keys[c.Key] = true
		if c.Mate != "" {
			require.True(t, catalog.HasConnector(c.Mate))
		}
	}
	for _, p := range catalog.Properties {
		require.False(t, keys[p.Key], p.Key)
		keys[p.Key] = true
		if p.Kind == Number {
			require.NotEmpty(t, p.Unit)
		}
	}
}

func TestRegistryMapCopies(t *testing.T) {
	first, second := Registry(), Registry()
	for _, mappings := range [][2]map[string][]string{
		{first.Presets, second.Presets}, {first.Methods, second.Methods},
	} {
		for key, values := range mappings[0] {
			if len(values) > 0 {
				original := values[0]
				values[0] = "changed"
				require.Equal(t, original, mappings[1][key][0])
			}
			delete(mappings[0], key)
			require.Contains(t, mappings[1], key)
		}
	}
}
