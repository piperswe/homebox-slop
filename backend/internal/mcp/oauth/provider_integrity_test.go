package oauth

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReviewPendingScopeOwnership(t *testing.T) {
	for _, consent := range []bool{false, true} {
		name := "ordinary"
		if consent {
			name = "consent-bound"
		}
		t.Run(name, func(t *testing.T) {
			p := NewProvider("synthetic-test-pepper-at-least-32-bytes-long")
			c, err := p.RegisterClient(ClientMetadata{RedirectURIs: []string{testCallbackURI}})
			require.NoError(t, err)
			scopes := []string{ScopeInventoryRead}
			req := PendingRequest{ClientID: c.ClientID, RedirectURI: testCallbackURI, CodeChallenge: pkceChallenge(testPKCEVerifier), Resource: "http://localhost:7745/mcp", Scopes: scopes}
			handle, _, err := p.StorePendingRequest(req)
			require.NoError(t, err)
			scopes[0] = ScopeInventoryDelete
			peeked, _, ok := p.PeekPendingRequest(handle)
			require.True(t, ok)
			assert.Equal(t, []string{ScopeInventoryRead}, peeked.Scopes)
			peeked.Scopes[0] = ScopeInventoryWrite
			var consumed PendingRequest
			if consent {
				userID := uuid.New()
				session := hashValue("fixture-browser-session")
				nonce, bound := p.bindConsentNonce(handle, userID, session)
				require.True(t, bound)
				var matched bool
				consumed, ok, matched, err = p.approvePending(handle, nonce, userID, session, func() error { return nil })
				require.NoError(t, err)
				require.True(t, matched)
			} else {
				consumed, ok = p.ConsumePendingRequest(handle)
			}
			require.True(t, ok)
			assert.Equal(t, []string{ScopeInventoryRead}, consumed.Scopes)
			_, _, ok = p.PeekPendingRequest(handle)
			require.False(t, ok)
			code := p.IssueCode(consumed, "synthetic-session")
			consumed.Scopes[0] = ScopeInventoryDelete
			pair, err := p.ExchangeAuthorizationCode(c, code, testPKCEVerifier, testCallbackURI, req.Resource)
			require.NoError(t, err)
			assert.Equal(t, ScopeInventoryRead, pair.Scope)
			info, err := p.VerifyAccessToken(pair.AccessToken, req.Resource)
			require.NoError(t, err)
			assert.Equal(t, []string{ScopeInventoryRead}, info.Scopes)
		})
	}
}

func TestReviewOAuthTokensRequireExpiryAndBinding(t *testing.T) {
	p := NewProvider("synthetic-test-pepper-at-least-32-bytes-long")
	c, err := p.RegisterClient(ClientMetadata{RedirectURIs: []string{testCallbackURI}})
	require.NoError(t, err)
	resource := "http://localhost:7745/mcp"
	claims := func() map[string]any {
		return map[string]any{"client": p.clientHash(c.ClientID), "resource": resource, "scope": ScopeInventoryRead, "hb": "synthetic-session"}
	}
	for _, tc := range []struct {
		name string
		exp  any
		omit bool
	}{
		{name: "missing", omit: true},
		{name: "null"},
		{name: "string", exp: "9999999999"},
		{name: "expired", exp: time.Now().Unix() - 1},
		{name: "zero", exp: 0},
		{name: "fractional", exp: float64(time.Now().Unix()+60) + 0.5},
		{name: "overflow", exp: 1e30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := claims()
			if !tc.omit {
				data["exp"] = tc.exp
			}
			access := Seal(TokenAccess, data, p.Key, nil)
			_, err := p.VerifyAccessToken(access, resource)
			var oe *OAuthError
			if assert.ErrorAs(t, err, &oe) {
				assert.Equal(t, "invalid_token", oe.Code)
				assert.Equal(t, 401, oe.Status)
			}
			refresh := Seal(TokenRefresh, data, p.Key, nil)
			_, err = p.RefreshSessionToken(c, refresh, resource)
			if assert.ErrorAs(t, err, &oe) {
				assert.Equal(t, "invalid_grant", oe.Code)
				assert.Equal(t, 400, oe.Status)
			}
			_, err = p.ExchangeRefreshToken(c, refresh, resource)
			if assert.ErrorAs(t, err, &oe) {
				assert.Equal(t, "invalid_grant", oe.Code)
			}
		})
	}
	ttl := int64(60)
	for _, tc := range []struct {
		name string
		cid  any
		omit bool
	}{
		{name: "missing", omit: true}, {name: "null"}, {name: "empty", cid: ""},
		{name: "whitespace", cid: " "}, {name: "wrong-type", cid: 123},
	} {
		t.Run("client-"+tc.name, func(t *testing.T) {
			data := claims()
			delete(data, "client")
			if !tc.omit {
				data["client"] = tc.cid
			}
			_, err := p.VerifyAccessToken(Seal(TokenAccess, data, p.Key, &ttl), resource)
			var oe *OAuthError
			if assert.ErrorAs(t, err, &oe) {
				assert.Equal(t, "invalid_token", oe.Code)
			}
			_, err = p.ExchangeRefreshToken(c, Seal(TokenRefresh, data, p.Key, &ttl), resource)
			if assert.ErrorAs(t, err, &oe) {
				assert.Equal(t, "invalid_grant", oe.Code)
			}
		})
	}
	valid := p.issueTokens(p.clientHash(c.ClientID), resource, "synthetic-session", []string{ScopeInventoryRead})
	info, err := p.VerifyAccessToken(valid.AccessToken, resource)
	require.NoError(t, err)
	require.Equal(t, p.clientHash(c.ClientID), info.ClientID)
	require.Greater(t, info.ExpiresAt, time.Now().Unix())
	_, err = p.ExchangeRefreshToken(c, valid.RefreshToken, resource)
	require.NoError(t, err)
	// Stateless client registrations intentionally have no token expiry.
	_, ok := Verify(TokenClient, c.ClientID, p.Key)
	require.True(t, ok)
}

func TestRegisteredClientMetadataRoundTrip(t *testing.T) {
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	meta := ClientMetadata{
		RedirectURIs: []string{testCallbackURI}, TokenEndpointAuthMethod: "none",
		GrantTypes: []string{grantRefreshToken, grantAuthorizationCode}, ResponseTypes: []string{"code"},
	}
	info, err := p.RegisterClient(meta)
	require.NoError(t, err)
	got, ok := p.GetClient(info.ClientID)
	require.True(t, ok)
	require.Equal(t, info, got)
	require.Equal(t, meta.GrantTypes, got.GrantTypes)
	require.Equal(t, meta.ResponseTypes, got.ResponseTypes)

	legacy, err := p.RegisterClient(ClientMetadata{RedirectURIs: []string{testCallbackURI}})
	require.NoError(t, err)
	got, ok = p.GetClient(legacy.ClientID)
	require.True(t, ok)
	require.Equal(t, legacy.ClientSecret, got.ClientSecret)
	require.Equal(t, []string{grantAuthorizationCode, grantRefreshToken}, got.GrantTypes)
	require.Equal(t, []string{"code"}, got.ResponseTypes)

	for _, change := range []func(*ClientMetadata){
		func(m *ClientMetadata) { m.TokenEndpointAuthMethod = "private_key_jwt" },
		func(m *ClientMetadata) { m.GrantTypes = []string{"client_credentials"} },
		func(m *ClientMetadata) { m.GrantTypes = []string{grantAuthorizationCode, grantAuthorizationCode} },
		func(m *ClientMetadata) { m.ResponseTypes = []string{"token"} },
		func(m *ClientMetadata) { m.ResponseTypes = []string{"code", "code"} },
		func(m *ClientMetadata) { m.RedirectURIs = []string{testCallbackURI, testCallbackURI} },
	} {
		request := meta
		change(&request)
		_, err := p.RegisterClient(request)
		var metadataError *OAuthError
		require.ErrorAs(t, err, &metadataError)
		require.Equal(t, errCodeInvalidClientMetadata, metadataError.Code)
	}
}
