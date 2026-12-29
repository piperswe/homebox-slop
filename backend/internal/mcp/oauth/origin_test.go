package oauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func TestLegacyOAuthResourceClaimsUseCanonicalOrigin(t *testing.T) {
	const resource = "https://example.test/mcp"
	const legacyResource = "HTTPS://Example.Test:0443/mcp"
	provider := NewProvider("synthetic-test-pepper-at-least-32-bytes-long")
	client, err := provider.RegisterClient(ClientMetadata{RedirectURIs: []string{testCallbackURI}})
	require.NoError(t, err)
	clientHash := provider.clientHash(client.ClientID)
	legacy := provider.issueTokens(clientHash, legacyResource, "synthetic-session", []string{ScopeInventoryRead})

	info, err := provider.VerifyAccessToken(legacy.AccessToken, resource)
	require.NoError(t, err)
	require.Equal(t, legacyResource, info.Resource)
	for _, requested := range []string{"", resource} {
		pair, err := provider.ExchangeRefreshToken(client, legacy.RefreshToken, requested)
		require.NoError(t, err)
		info, err := provider.VerifyAccessToken(pair.AccessToken, resource)
		require.NoError(t, err)
		require.Equal(t, resource, info.Resource)
	}

	for _, invalid := range []string{"/mcp", resource + "?", "https://user@example.test/mcp"} {
		pair := provider.issueTokens(clientHash, invalid, "synthetic-session", []string{ScopeInventoryRead})
		_, err := provider.VerifyAccessToken(pair.AccessToken, resource)
		require.Error(t, err)
		_, err = provider.ExchangeRefreshToken(client, pair.RefreshToken, "")
		require.Error(t, err)
	}
}

func TestOAuthCallbackRetainsRegisteredURIBytes(t *testing.T) {
	const callback = "https://example.test:8443/cb"
	for _, raw := range []string{callback, callback + "?", callback + "?z=a%20b&a=%2f", callback + "?a=1&"} {
		separator := "?"
		if strings.HasSuffix(raw, "?") || strings.HasSuffix(raw, "&") {
			separator = ""
		} else if strings.Contains(raw, "?") {
			separator = "&"
		}
		for _, params := range []url.Values{
			{"code": {"fixture-code"}, "state": {"fixture+state"}},
			{"error": {"access_denied"}},
		} {
			got, err := buildRedirectURL(raw, params)
			require.NoError(t, err)
			require.Equal(t, raw+separator+params.Encode(), got)
		}
	}
	for _, raw := range []string{
		callback + " ", callback + "?display=hello world", "https://example.test:65536/cb",
		"https://example.test]/cb", "https://[example.test]/cb", "https://::1/cb",
	} {
		require.Error(t, validateRedirectURI(raw))
	}
	require.NoError(t, validateRedirectURI("http://[::1]:5173/callback"))
}
