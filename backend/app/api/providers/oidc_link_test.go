package providers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers/oidcfake"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	oidcTestNonce    = "nonce"
	oidcTestVerifier = "verifier"
)

func newLinkTestProvider(t *testing.T, idp *oidcfake.IdP) *OIDCProvider {
	t.Helper()
	conf := oidcConf(idp.URL, "")
	conf.StateExpiry = time.Minute
	p, err := NewOIDCProvider(nil, conf, &config.Options{}, &config.WebConfig{AppBase: "/"}, false, "synthetic-oidc-flow-key")
	require.NoError(t, err)
	return p
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestLinkFlowSetsIntentAndReturnsVerifiedIdentity(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	uid := uuid.New()

	start := httptest.NewRecorder()
	authURL, err := p.InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/api/v1/users/self/oidc/link", nil), uid)
	require.NoError(t, err)

	u, err := url.Parse(authURL)
	require.NoError(t, err)
	idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get(oidcTestNonce) })
	state := u.Query().Get("state")

	cookies := start.Result().Cookies()
	link := cookieNamed(cookies, oidcLinkCookie)
	require.NotNil(t, link)
	assert.Equal(t, uid.String(), link.Value)
	assert.True(t, link.HttpOnly)

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(state), nil)
	for _, c := range cookies {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}

	got, ok := p.LinkIntent(cb)
	require.True(t, ok)
	assert.Equal(t, uid, got)

	res := httptest.NewRecorder()
	identity, err := p.HandleLinkCallback(res, cb)
	require.NoError(t, err)
	assert.Equal(t, idp.URL, identity.Issuer)
	assert.Equal(t, "idp-sub", identity.Subject)
	assert.Equal(t, "user@example.com", identity.Email)
	assert.True(t, identity.EmailVerified, "email_verified is read even when verify_email is off")

	cleared := cookieNamed(res.Result().Cookies(), oidcLinkCookie)
	require.NotNil(t, cleared, "callback must clear the link intent")
	assert.Empty(t, cleared.Value)
}

// TestLoginFlowClearsStaleLinkIntent: an abandoned link attempt must not turn a
// later sign-in into a link.
func TestLoginFlowClearsStaleLinkIntent(t *testing.T) {
	p := newLinkTestProvider(t, oidcfake.New(t))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc", nil)
	req.AddCookie(&http.Cookie{Name: oidcLinkCookie, Value: uuid.NewString()})
	_, err := p.InitiateOIDCFlow(rec, req)
	require.NoError(t, err)

	c := cookieNamed(rec.Result().Cookies(), oidcLinkCookie)
	require.NotNil(t, c)
	assert.Empty(t, c.Value)
	assert.True(t, c.Expires.Before(time.Now()))
}

func TestLinkCallbackRejectsStateMismatch(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)

	start := httptest.NewRecorder()
	_, err := p.InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/x", nil), uuid.New())
	require.NoError(t, err)

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/cb?code=c&state=forged", nil)
	for _, c := range start.Result().Cookies() {
		cb.AddCookie(c)
	}
	res := httptest.NewRecorder()
	_, err = p.HandleLinkCallback(res, cb)
	require.ErrorIs(t, err, ErrOIDCStateMismatch)
	require.Empty(t, res.Result().Cookies(), "stale callback must not clear newer flow cookies")
}

// callbackForTest supplies the flow's actual cookies and signs the ID token
// with the nonce from its authorization URL using the loopback IdP.
func callbackForTest(t *testing.T, p *OIDCProvider, idp *oidcfake.IdP, uid uuid.UUID) *http.Request {
	t.Helper()
	start := httptest.NewRecorder()
	var authURL string
	if uid != uuid.Nil {
		var err error
		authURL, err = p.InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/x", nil), uid)
		require.NoError(t, err)
	} else {
		_, err := p.InitiateOIDCFlow(start, httptest.NewRequest(http.MethodGet, "http://homebox.test/x", nil))
		require.NoError(t, err)
		authURL = start.Header().Get("Location")
	}
	u, err := url.Parse(authURL)
	require.NoError(t, err)
	idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get(oidcTestNonce) })
	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/cb?code=c&state="+url.QueryEscape(u.Query().Get("state")), nil)
	for _, c := range start.Result().Cookies() {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}
	return cb
}

func TestOIDCNonceUsesVerifiedIDTokenOnly(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	uid := uuid.New()
	t.Run("userinfo cannot override nonce", func(t *testing.T) {
		cb := callbackForTest(t, p, idp, uid)
		idp.Set(func(i *oidcfake.IdP) {
			i.UserInfo = map[string]any{"sub": i.Subject, "email": i.Email, oidcTestNonce: "other"}
		})
		_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
		require.NoError(t, err)
	})
	t.Run("userinfo cannot supply missing nonce", func(t *testing.T) {
		cb := callbackForTest(t, p, idp, uid)
		idp.Set(func(i *oidcfake.IdP) {
			i.UserInfo = map[string]any{"sub": i.Subject, "email": i.Email, oidcTestNonce: i.Nonce}
			i.Nonce = ""
		})
		_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
		require.Error(t, err)
	})
}

func TestOIDCIdentityUsesVerifiedIDTokenAndMatchingUserInfo(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	uid := uuid.New()
	for _, tc := range []struct {
		name      string
		subject   any
		wantError bool
	}{
		{"mismatched subject", "other-sub", true},
		{"missing subject", nil, true},
		{"empty subject", "", true},
		{"matching subject", "idp-sub", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cb := callbackForTest(t, p, idp, uid)
			idp.Set(func(i *oidcfake.IdP) {
				i.UserInfo = map[string]any{"iss": "https://other.example", "email": "profile@example.com", "email_verified": true}
				if tc.subject != nil {
					i.UserInfo["sub"] = tc.subject
				}
			})
			identity, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, idp.URL, identity.Issuer)
			require.Equal(t, "idp-sub", identity.Subject)
			require.Equal(t, "profile@example.com", identity.Email, "matching UserInfo still supplies profile data")
		})
	}
}

func TestLoginFlowCannotBecomeLinkFlow(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	cb := callbackForTest(t, p, idp, uuid.Nil)
	cb.AddCookie(&http.Cookie{Name: oidcLinkCookie, Value: uuid.NewString()})
	_, ok := p.LinkIntent(cb)
	assert.False(t, ok, "untrusted cookie must not convert login to a link")
	_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
	require.Error(t, err)
}

func TestLinkFlowCannotChangeUserOrReuseDifferentFlowCookies(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	uid := uuid.New()
	cb := callbackForTest(t, p, idp, uid)
	// Substitute a different link owner while retaining the IdP round trip.
	cookies := cb.Cookies()
	cb.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name == oidcLinkCookie {
			c.Value = uuid.NewString()
		}
		cb.AddCookie(c)
	}
	_, ok := p.LinkIntent(cb)
	assert.False(t, ok)
	_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
	require.Error(t, err)
}

func TestOIDCAllowedGroupsNeverMatchBlankEntries(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	p.config.AllowedGroups = "admins,"
	for _, group := range []any{"", []string{""}, "  "} {
		cb := callbackForTest(t, p, idp, uuid.New())
		idp.Set(func(i *oidcfake.IdP) { i.Groups = group })
		_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
		require.Error(t, err)
	}
	cb := callbackForTest(t, p, idp, uuid.New())
	idp.Set(func(i *oidcfake.IdP) { i.Groups = "admins" })
	_, err := p.HandleLinkCallback(httptest.NewRecorder(), cb)
	require.NoError(t, err)
	p.config.AllowedGroups = " "
	cb = callbackForTest(t, p, idp, uuid.New())
	idp.Set(func(i *oidcfake.IdP) { i.Groups = "" })
	_, err = p.HandleLinkCallback(httptest.NewRecorder(), cb)
	require.Error(t, err)
}

func TestSignedOIDCStateBindsPurposeOwnerAndCookiesWithExpiry(t *testing.T) {
	idp := oidcfake.New(t)
	p := newLinkTestProvider(t, idp)
	// The same deployment secret allows another application instance to
	// validate the same flow; no process-local map or routing affinity needed.
	other := newLinkTestProvider(t, idp)
	uid := uuid.New()
	state := p.signFlowState("random", oidcTestNonce, oidcTestVerifier, uid, time.Now().Add(time.Minute))
	got, ok := other.verifyFlowState(state, oidcTestNonce, oidcTestVerifier, uid.String())
	require.True(t, ok)
	require.Equal(t, uid, got)
	for _, tc := range []struct{ name, state, nonce, verifier, uid string }{
		{"other nonce", state, "different", oidcTestVerifier, uid.String()},
		{"other PKCE", state, oidcTestNonce, "different", uid.String()},
		{"other user", state, oidcTestNonce, oidcTestVerifier, uuid.NewString()},
		{"missing user", state, oidcTestNonce, oidcTestVerifier, ""},
		{"tampered state", state + "x", oidcTestNonce, oidcTestVerifier, uid.String()},
		{"expired state", p.signFlowState("random", oidcTestNonce, oidcTestVerifier, uid, time.Now().Add(-time.Second)), oidcTestNonce, oidcTestVerifier, uid.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := p.verifyFlowState(tc.state, tc.nonce, tc.verifier, tc.uid)
			require.False(t, ok)
		})
	}
	// Removing or replacing the purpose marker cannot convert a link into a login.
	_, ok = p.verifyFlowState(strings.Replace(state, ".link.", ".login.", 1), oidcTestNonce, oidcTestVerifier, "")
	require.False(t, ok)
	login := p.signFlowState("random", oidcTestNonce, oidcTestVerifier, uuid.Nil, time.Now().Add(time.Minute))
	got, ok = p.verifyFlowState(login, oidcTestNonce, oidcTestVerifier, uid.String())
	require.True(t, ok, "stray link cookie must not turn a login flow into a link")
	require.Equal(t, uuid.Nil, got)
}
