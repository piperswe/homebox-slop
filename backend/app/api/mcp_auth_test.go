package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const (
	keyMethod       = "method"
	keyJSONRPC      = "jsonrpc"
	keyClientID     = "client_id"
	keyRedirectURI  = "redirect_uri"
	keyEmail        = "email"
	keyPassword     = "password"
	keyLocationID   = "locationId"
	keyParentID     = "parentId"
	mcpTestEmail    = "auth-test@example.com"
	mcpTestPassword = "correct horse battery staple"
	mcpTestRedirect = "http://127.0.0.1:4444/cb"
	mcpTestVerifier = "pkce-verifier-value-for-testing-1234567890-abcdef"
)

func mcpForm(r http.Handler, target string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func mcpJSON(r http.Handler, method, target string, payload any, origin string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(method, target, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// sessionCookies are the two cookies v1.GetCookies requires.
func sessionCookies(token string) []*http.Cookie {
	return []*http.Cookie{
		{Name: testSessionCookie, Value: token},
		{Name: testRememberCookie, Value: "true"},
	}
}

type mcpBrowser struct {
	t        *testing.T
	r        *chi.Mux
	origin   string
	resource string
	client   oauth.ClientInfo
	handle   string
	cookies  []*http.Cookie
}

func newMCPBrowser(t *testing.T, r *chi.Mux, resource ...string) *mcpBrowser {
	t.Helper()
	reg := httptest.NewRecorder()
	r.ServeHTTP(reg, httptest.NewRequest(http.MethodPost, "/mcp/oauth/register",
		strings.NewReader(`{"redirect_uris":["`+mcpTestRedirect+`"],"token_endpoint_auth_method":"none"}`)))
	require.Equal(t, http.StatusCreated, reg.Code)
	b := &mcpBrowser{t: t, r: r, origin: "https://hb.example"}
	require.NoError(t, json.Unmarshal(reg.Body.Bytes(), &b.client))

	sum := sha256.Sum256([]byte(mcpTestVerifier))
	q := url.Values{
		"response_type": {"code"}, keyClientID: {b.client.ClientID}, keyRedirectURI: {mcpTestRedirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	if len(resource) != 0 {
		b.resource = resource[0]
		q.Set("resource", b.resource)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mcp/oauth/authorize?"+q.Encode(), nil))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	u, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	b.handle = u.Query().Get("oauth_request")
	require.NotEmpty(t, b.handle)
	b.cookies = rec.Result().Cookies()
	return b
}

func (b *mcpBrowser) consentNonce(sessionToken string) string {
	b.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/mcp/oauth/request?request="+url.QueryEscape(b.handle), nil)
	for _, c := range append(sessionCookies(sessionToken), b.cookies...) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.r.ServeHTTP(rec, req)
	require.Equal(b.t, http.StatusOK, rec.Code, rec.Body.String())
	var meta struct {
		ConsentNonce string `json:"consentNonce"`
	}
	require.NoError(b.t, json.Unmarshal(rec.Body.Bytes(), &meta))
	return meta.ConsentNonce
}

func (b *mcpBrowser) consent(sessionToken string, scopes ...string) *httptest.ResponseRecorder {
	body := map[string]any{"request": b.handle, "consentNonce": b.consentNonce(sessionToken)}
	if len(scopes) > 0 {
		body["scopes"] = scopes
	}
	return mcpJSON(b.r, http.MethodPost, "/mcp/oauth/consent",
		body,
		b.origin,
		append(sessionCookies(sessionToken), b.cookies...)...)
}

// tokens redeems the code returned by a successful JSON consent response.
func (b *mcpBrowser) tokens(rec *httptest.ResponseRecorder) oauth.TokenResponse {
	b.t.Helper()
	require.Equal(b.t, http.StatusOK, rec.Code, rec.Body.String())
	var redir struct {
		RedirectURL string `json:"redirectUrl"`
	}
	require.NoError(b.t, json.Unmarshal(rec.Body.Bytes(), &redir))
	u, err := url.Parse(redir.RedirectURL)
	require.NoError(b.t, err)
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {u.Query().Get("code")},
		"code_verifier": {mcpTestVerifier}, keyClientID: {b.client.ClientID},
		keyRedirectURI: {mcpTestRedirect},
	}
	if b.resource != "" {
		form.Set("resource", b.resource)
	}
	res := mcpForm(b.r, "/mcp/oauth/token", form)
	require.Equal(b.t, http.StatusOK, res.Code, res.Body.String())
	var out oauth.TokenResponse
	require.NoError(b.t, json.Unmarshal(res.Body.Bytes(), &out))
	return out
}

func (b *mcpBrowser) refresh(tok oauth.TokenResponse) *httptest.ResponseRecorder {
	return mcpForm(b.r, "/mcp/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tok.RefreshToken}, keyClientID: {b.client.ClientID},
	})
}

var mcpListTools = map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/list"}

func TestMCPRejectsAttachmentTokens(t *testing.T) {
	a, r, _, _ := newMCPTestRouter(t)
	tokens, err := a.services.User.Login(context.Background(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err)

	assert.Equal(t, http.StatusUnauthorized, mcpPost(r, tokens.AttachmentToken, mcpListTools).Code)
	assert.Equal(t, http.StatusOK, mcpPost(r, tokens.Raw, mcpListTools).Code)

	b := newMCPBrowser(t, r)
	assert.Equal(t, http.StatusUnauthorized, b.consent(tokens.AttachmentToken).Code)
}

func TestNewGrantSessionRequiresFullSession(t *testing.T) {
	ctx := context.Background()
	a, tokens := newAuthTestApp(t)
	auth := homeboxOAuthAuthenticator{app: a}
	// The attachment credential still resolves its own limited user and
	// remains usable for attachment reads, but cannot mint another session.
	_, err := a.services.User.GetSelf(ctx, tokens.AttachmentToken)
	require.NoError(t, err)
	for _, token := range []string{tokens.AttachmentToken, "unknown", ""} {
		raw, err := auth.NewGrantSession(ctx, token)
		require.Error(t, err)
		require.Empty(t, raw)
	}
	raw, err := auth.NewGrantSession(ctx, tokens.Raw)
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	usr, ok, err := a.userSession(ctx, raw)
	require.NoError(t, err)
	require.True(t, ok)
	original, err := a.services.User.GetSelf(ctx, tokens.Raw)
	require.NoError(t, err)
	require.Equal(t, original.ID, usr.ID)
	require.NoError(t, a.services.User.Logout(ctx, tokens.Raw))
	raw, err = auth.NewGrantSession(ctx, tokens.Raw)
	require.Error(t, err)
	require.Empty(t, raw)
}

func TestMCPGrantHasItsOwnSession(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	fromConsent := b.tokens(b.consent(sessionTok))

	// Logging out of the web UI does not end the grant.
	require.NoError(t, a.services.User.Logout(ctx, sessionTok))
	assert.Equal(t, http.StatusOK, mcpPost(r, fromConsent.AccessToken, mcpListTools).Code)
	assert.Equal(t, http.StatusOK, b.refresh(fromConsent).Code)

	// Logging out everywhere revokes access and refresh tokens alike.
	usr, err := a.repos.Users.GetOneEmail(ctx, mcpTestEmail)
	require.NoError(t, err)
	_, err = a.services.User.LogoutAll(ctx, usr.ID)
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, mcpPost(r, fromConsent.AccessToken, mcpListTools).Code)
	res := b.refresh(fromConsent)
	assert.Equal(t, http.StatusBadRequest, res.Code)
	assert.Contains(t, res.Body.String(), "invalid_grant")
}

func TestMCPPasswordChangeRevokesGrants(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	tok := b.tokens(b.consent(sessionTok))

	usr, err := a.services.User.GetSelf(ctx, sessionTok)
	require.NoError(t, err)
	webCtx := services.NewContext(services.SetUserCtx(ctx, &usr, sessionTok))
	require.True(t, a.services.User.ChangePassword(webCtx, mcpTestPassword, "a new long password"))

	assert.Equal(t, http.StatusBadRequest, b.refresh(tok).Code)
}

func TestMCPRefreshRenewsTheSession(t *testing.T) {
	ctx := context.Background()
	a, r, sessionTok, _ := newMCPTestRouter(t)
	b := newMCPBrowser(t, r)
	tok := b.tokens(b.consent(sessionTok))

	provider := oauth.NewProvider(a.conf.Auth.APIKeyPepper)
	_, err := provider.VerifyAccessToken(tok.AccessToken, "")
	require.Error(t, err)
	info, err := provider.VerifyAccessToken(tok.AccessToken, "https://hb.example/mcp")
	require.NoError(t, err)
	require.NotEqual(t, sessionTok, info.HomeboxToken)
	hash := hasher.HashToken(info.HomeboxToken)

	ok, err := a.repos.AuthTokens.ExtendToken(ctx, hash, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, ok)

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.Equal(t, http.StatusOK, b.refresh(tok).Code)
		}()
	}
	wg.Wait()
	assert.Equal(t, http.StatusOK, mcpPost(r, tok.AccessToken, mcpListTools).Code)
	auth := homeboxOAuthAuthenticator{app: a}
	alive, err := auth.RenewSession(ctx, info.HomeboxToken)
	require.NoError(t, err)
	assert.True(t, alive)

	require.NoError(t, a.services.User.Logout(ctx, info.HomeboxToken))
	ok, err = a.repos.AuthTokens.ExtendToken(ctx, hash, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, http.StatusBadRequest, b.refresh(tok).Code)
}

// Behind a proxy that sends multi-hop X-Forwarded-Proto, the authorization
// server and the MCP endpoint must agree on the origin.
func TestMCPOriginBehindProxy(t *testing.T) {
	_, r, sessionTok, _ := newMCPTestRouter(t, func(c *config.Config) {
		c.Options.Hostname = ""
		c.Options.TrustProxy = true
	})
	proxied := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Header.Set("X-Forwarded-Proto", "https, http")
		r.ServeHTTP(w, req)
	})
	mux := chi.NewMux()
	mux.Handle("/*", proxied)

	b := newMCPBrowser(t, mux)
	b.origin = "https://example.com"
	tok := b.tokens(b.consent(sessionTok))
	assert.Equal(t, http.StatusOK, mcpPost(mux, tok.AccessToken, mcpListTools).Code)
}

func TestMCPResourceCanonicalOriginAcrossGrantFlow(t *testing.T) {
	_, router, session, _ := newMCPTestRouter(t, func(c *config.Config) {
		c.Options.Hostname = " "
		c.Options.TrustProxy = true
	})
	mux := chi.NewMux()
	mux.Handle("/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-Proto", "https")
		if r.URL.Path == "/mcp" {
			r.Host = "HB.EXAMPLE:0443"
		} else {
			r.Host = "hb.example"
		}
		router.ServeHTTP(w, r)
	}))
	const resource = "HTTPS://HB.Example:0443/mcp"
	b := newMCPBrowser(t, mux, resource)
	tok := b.tokens(b.consent(session))
	require.Equal(t, http.StatusOK, mcpPost(mux, tok.AccessToken, mcpListTools).Code)
	form := url.Values{
		paramGrantType: {"refresh_token"}, "refresh_token": {tok.RefreshToken}, keyClientID: {b.client.ClientID},
		"resource": {resource},
	}
	rec := mcpForm(mux, "/mcp/oauth/token", form)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var refreshed oauth.TokenResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refreshed))
	require.Equal(t, http.StatusOK, mcpPost(mux, refreshed.AccessToken, mcpListTools).Code)
	for _, invalid := range []string{"/mcp", "https://hb.example/other", "https://other.example/mcp", "https://hb.example/mcp?", "https://hb.example/mcp#"} {
		form.Set("resource", invalid)
		require.Equal(t, http.StatusBadRequest, mcpForm(mux, "/mcp/oauth/token", form).Code, invalid)
	}
}

func TestMCPUnavailableOriginRejectsKnownEndpoints(t *testing.T) {
	_, router, session, key := newMCPTestRouter(t, func(c *config.Config) {
		c.Options.Hostname = "https://"
	})
	for _, endpoint := range []struct{ method, path string }{
		{http.MethodGet, "/.well-known/oauth-protected-resource"},
		{http.MethodGet, "/.well-known/oauth-protected-resource/mcp"},
		{http.MethodGet, "/.well-known/oauth-authorization-server"},
		{http.MethodPost, "/mcp/oauth/register"},
		{http.MethodGet, "/mcp/oauth/authorize"},
		{http.MethodGet, "/mcp/oauth/request"},
		{http.MethodPost, "/mcp/oauth/consent"},
		{http.MethodPost, "/mcp/oauth/deny"},
		{http.MethodGet, "/mcp/oauth/oidc"},
		{http.MethodGet, "/mcp/oauth/oidc/complete"},
		{http.MethodPost, "/mcp/oauth/token"},
		{http.MethodPost, "/mcp"},
	} {
		for _, token := range []string{session, key} {
			req := httptest.NewRequest(endpoint.method, endpoint.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code, endpoint.path)
			require.Contains(t, rec.Body.String(), "invalid_request")
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			require.Empty(t, rec.Header().Get("WWW-Authenticate"))
		}
	}
	for _, endpoint := range []struct {
		path   string
		status int
	}{
		{"/mcp/oauth/unknown", http.StatusNotFound},
		{"/mcp/oauth/token", http.StatusMethodNotAllowed},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, endpoint.path, nil))
		require.Equal(t, endpoint.status, rec.Code)
	}
}
