package ai

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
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
	contracts["example"] = contract{label: "Example", protocol: protocolOpenAI, endpoint: true, operations: []string{opEmbed}}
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

func TestContractTable(t *testing.T) {
	for id, c := range reviewedContracts() {
		require.NotEqual(t, c.endpoint, c.origin != "", id)
		for _, op := range c.operations {
			if op == opList {
				continue
			} // GET has no request body.
			if op == opCrossModal || op == opJoint {
				op = opImage
			}
			for _, format := range append([]string{""}, c.formats[op]...) {
				key := variant(op, format)
				require.NotEqual(t, slices.Contains(c.translated, key), c.dialects[key] != "", "%s %s needs exactly one translator or native dialect", id, key)
			}
		}
		for _, op := range c.translated {
			require.Contains(t, c.operations, op, id)
		}
		for _, table := range []map[string]string{c.routes, c.dialects} {
			for key := range table {
				op, format, found := strings.Cut(key, "+")
				require.Contains(t, c.operations, op, id)
				if found {
					require.Contains(t, c.formats[op], format, id)
				}
			}
		}
		for op, formats := range c.formats {
			require.Contains(t, c.operations, op, id)
			for _, format := range formats {
				require.Contains(t, c.routes, variant(op, format), id)
			}
		}
		for op := range c.requires {
			require.Contains(t, c.operations, op, id)
		}
	}
}
