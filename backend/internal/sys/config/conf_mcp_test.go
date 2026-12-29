package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewStoresCanonicalMCPOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		" http://LOCALHOST:07745/ ":      "http://localhost:7745",
		"HTTPS://Inventory.Example:0443": "https://inventory.example",
		"http://[::1]:7745":              "http://[::1]:7745",
		"  ":                             "",
	} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("HBOX_MCP_PUBLIC_URL", raw)
			cfg, err := New("test", "test")
			require.NoError(t, err)
			require.Equal(t, want, cfg.MCP.PublicURL)
		})
	}
}

func TestMCPRejectsMalformedAndNonlocalPlaintextOrigins(t *testing.T) {
	for _, raw := range []string{"https://:443", "https://.", "https://example.com:65536", "http://example.com",
		"https://user:secret@example.com", "https://example.com?", "https://example.com#"} {
		t.Setenv("HBOX_MCP_PUBLIC_URL", raw)
		_, err := New("test", "test")
		require.ErrorContains(t, err, "mcp.public_url")
		require.NotContains(t, err.Error(), raw)
	}
}
