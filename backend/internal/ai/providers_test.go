package ai

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stretchr/testify/require"
)

func TestProviderManifest(t *testing.T) {
	data, err := json.MarshalIndent(ProviderDescriptors(), "", "  ")
	require.NoError(t, err)
	data = append(data, '\n')
	const golden = "testdata/providers.json"
	if os.Getenv("HOMEBOX_WRITE_PROVIDER_MANIFEST") == "1" {
		require.NoError(t, os.WriteFile(golden, data, 0644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	require.Equal(t, string(want), string(data), "review SDK transport changes before regenerating with HOMEBOX_WRITE_PROVIDER_MANIFEST=1")
}

func TestProviderChanges(t *testing.T) {
	contracts := reviewedContracts()
	contracts["example"] = contract{"Example", protocolOpenAI, true, []string{opEmbed}}
	m := buildManifest([]schemas.ModelProvider{"example", "unknown"}, []schemas.ModelProvider{"example"}, contracts)
	require.Equal(t, "example", m.Providers[0].ID)
	require.True(t, m.Providers[0].Ready)
	require.Equal(t, m.Providers[0].Fields, m.Protocols[0].Fields)
	require.True(t, m.Protocols[0].Custom)
	unknown := m.Providers[len(m.Providers)-1]
	require.False(t, unknown.Ready)
	require.NotEmpty(t, unknown.Reason)
	require.Empty(t, unknown.Fields)
	require.Empty(t, unknown.Operations)
}
