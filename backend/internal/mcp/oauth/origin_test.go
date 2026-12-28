package oauth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestOriginValidatesFallbackAndExplicitConfiguration(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://internal/mcp", nil)
	configured := func(value string) func(*http.Request) string {
		return func(*http.Request) string { return value }
	}
	require.Equal(t, "http://internal", RequestOrigin(req, configured("   "), nil))
	require.Equal(t, "https://example.test", RequestOrigin(req, configured(" HTTPS://Example.Test:0443/ "), nil))
	require.Empty(t, RequestOrigin(req, configured("https://example.test///"), nil))
	req.Host = ""
	require.Empty(t, RequestOrigin(req, nil, nil))
	require.Empty(t, RequestOrigin(nil, nil, nil))
	require.Empty(t, ProtectedResourceMetadataURL("http://", "/"))
}

func TestCanonicalResourcePreservesExactEscapedPath(t *testing.T) {
	const resource = "https://example.test/slot%2Fone/mcp"
	require.Equal(t, resource, canonicalResource("HTTPS://Example.Test:0443/slot%2Fone/mcp"))
	require.NotEqual(t, resource, canonicalResource("https://example.test/slot/one/mcp"))
	require.NotEqual(t, resource, canonicalResource("https://example.test/slot%2fone/mcp"))
	for _, raw := range []string{"/mcp", "https://example.test", "https://example.test/mcp?", "https://example.test/mcp#", "https://example.test/root path/mcp"} {
		require.Empty(t, canonicalResource(raw), raw)
	}
}
