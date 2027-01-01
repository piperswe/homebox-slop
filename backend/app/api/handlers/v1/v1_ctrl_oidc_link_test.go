package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers/oidcfake"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

type oidcLinkHarness struct {
	ctrl  *V1Controller
	idp   *oidcfake.IdP
	repos *repo.AllRepos
}

func newOIDCLinkHarness(t *testing.T) *oidcLinkHarness {
	t.Helper()
	ctx := context.Background()

	client, err := ent.Open("sqlite3", "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))

	repos := repo.New(client, eventbus.New(), config.Storage{PrefixPath: "/", ConnString: "file://" + os.TempDir()},
		"mem://{{ .Topic }}", config.Thumbnail{}, nil)
	svc := services.New(repos)

	idp := oidcfake.New(t)
	conf := &config.Config{Web: config.WebConfig{AppBase: "/"}, OIDC: config.OIDCConf{
		Enabled:        true,
		IssuerURL:      idp.URL,
		ClientID:       "homebox",
		ClientSecret:   "secret",
		StateExpiry:    time.Minute,
		RequestTimeout: 5 * time.Second,
	}}
	p, err := providers.NewOIDCProvider(svc.User, &conf.OIDC, &conf.Options, &conf.Web, false, "synthetic-oidc-flow-key")
	require.NoError(t, err)

	ctrl := &V1Controller{svc: svc, repo: repos, config: conf}
	ctrl.oidcProvider.Store(p)

	return &oidcLinkHarness{
		ctrl:  ctrl,
		idp:   idp,
		repos: repos,
	}
}

// newUser creates a password account and returns it with a live session token.
func (h *oidcLinkHarness) newUser(t *testing.T, email string) (repo.UserOut, string) {
	t.Helper()
	ctx := context.Background()
	group, err := h.repos.Groups.GroupCreate(ctx, "g-"+email, uuid.Nil)
	require.NoError(t, err)
	hash, err := hasher.HashPassword("pw-" + email)
	require.NoError(t, err)
	_, err = h.repos.Users.Create(ctx, repo.UserCreate{Name: email, Email: email, Password: &hash, DefaultGroupID: group.ID})
	require.NoError(t, err)

	tok, err := h.ctrl.svc.User.Login(ctx, email, "pw-"+email, false)
	require.NoError(t, err)
	usr, err := h.repos.Users.GetOneEmail(ctx, email)
	require.NoError(t, err)
	return usr, tok.Raw
}

// callback drives a provider round trip: it starts a flow (a link flow for
// linkUID, a login flow when linkUID is nil), lets the fake IdP answer, and
// runs the callback handler with the flow cookies plus sessionToken (if any).
// It returns the redirect location.
func (h *oidcLinkHarness) callback(t *testing.T, linkUID uuid.UUID, sessionToken string) string {
	t.Helper()
	start := httptest.NewRecorder()
	var authURL string
	if linkUID != uuid.Nil {
		u, err := h.ctrl.oidcProvider.Load().InitiateLinkFlow(start, httptest.NewRequest(http.MethodPost, "http://homebox.test/api/v1/users/self/oidc/link", nil), linkUID)
		require.NoError(t, err)
		authURL = u
	} else {
		_, err := h.ctrl.oidcProvider.Load().InitiateOIDCFlow(start, httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc", nil))
		require.NoError(t, err)
		authURL = start.Header().Get("Location")
	}

	u, err := url.Parse(authURL)
	require.NoError(t, err)
	h.idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get("nonce") })

	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(u.Query().Get("state")), nil)
	for _, c := range start.Result().Cookies() {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}
	if sessionToken != "" {
		cb.AddCookie(&http.Cookie{Name: cookieNameToken, Value: sessionToken})
		cb.AddCookie(&http.Cookie{Name: cookieNameRemember, Value: "false"})
	}

	rec := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCCallback()(rec, cb))
	require.Equal(t, http.StatusFound, rec.Code)
	return rec.Header().Get("Location")
}

func (h *oidcLinkHarness) subjectOf(t *testing.T, email string) *string {
	t.Helper()
	u, err := h.repos.Users.GetOneEmail(context.Background(), email)
	require.NoError(t, err)
	return u.OidcSubject
}

func TestOIDCCallback_LinksForTheSignedInUser(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, aliceTok := h.newUser(t, "alice@example.com")
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject, i.Email = "alice-idp", "someone-else@example.com" })

	assert.Equal(t, "/profile?oidc_linked=1", h.callback(t, alice.ID, aliceTok))
	sub := h.subjectOf(t, alice.Email)
	require.NotNil(t, sub)
	assert.Equal(t, "alice-idp", *sub)

	// Afterwards the identity signs in as alice.
	assert.Equal(t, "/home?oidc_return=1", h.callback(t, uuid.Nil, ""))
}

// TestOIDCCallback_RefusesLinkForAnotherSession: the link intent cookie names
// alice, but the browser finishing the flow is signed in as bob. Nothing links.
func TestOIDCCallback_RefusesLinkForAnotherSession(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, _ := h.newUser(t, "alice2@example.com")
	bob, bobTok := h.newUser(t, "bob2@example.com")
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject = "mismatch-idp" })

	assert.Equal(t, "/profile?oidc_error=oidc_link_failed", h.callback(t, alice.ID, bobTok))
	assert.Nil(t, h.subjectOf(t, alice.Email))
	assert.Nil(t, h.subjectOf(t, bob.Email))
}

func TestOIDCCallback_RefusesAttachmentTokenSession(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, _ := h.newUser(t, "attachment-link@example.com")
	tokens, err := h.ctrl.svc.User.Login(context.Background(), alice.Email, "pw-"+alice.Email, false)
	require.NoError(t, err)
	require.NotEmpty(t, tokens.AttachmentToken)
	_, err = h.ctrl.svc.User.GetSelf(context.Background(), tokens.AttachmentToken)
	require.NoError(t, err)
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject = "attachment-link-idp" })
	assert.Equal(t, "/profile?oidc_error=oidc_link_failed", h.callback(t, alice.ID, tokens.AttachmentToken))
	assert.Nil(t, h.subjectOf(t, alice.Email))
}

func TestOIDCCallback_RefusesLinkWithoutSession(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, _ := h.newUser(t, "alice3@example.com")

	assert.Equal(t, "/profile?oidc_error=oidc_link_failed", h.callback(t, alice.ID, ""))
	assert.Nil(t, h.subjectOf(t, alice.Email))
}

func TestOIDCCallback_RefusesIdentityLinkedElsewhere(t *testing.T) {
	h := newOIDCLinkHarness(t)
	alice, aliceTok := h.newUser(t, "alice4@example.com")
	bob, bobTok := h.newUser(t, "bob4@example.com")
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject = "shared-idp" })

	require.Equal(t, "/profile?oidc_linked=1", h.callback(t, alice.ID, aliceTok))
	assert.Equal(t, "/profile?oidc_error=oidc_link_identity_in_use", h.callback(t, bob.ID, bobTok))
	assert.Nil(t, h.subjectOf(t, bob.Email))
}

// TestOIDCCallback_LoginWithExistingEmailIsRefused is the GHSA-9ppj-qp4r-5fqx
// scenario end to end: an IdP identity carrying a victim's (verified) email must
// not sign in as the victim.
func TestOIDCCallback_LoginWithExistingEmailIsRefused(t *testing.T) {
	h := newOIDCLinkHarness(t)
	victim, _ := h.newUser(t, "victim@example.com")
	h.idp.Set(func(i *oidcfake.IdP) {
		i.Subject, i.Email, i.EmailVerified = "attacker-idp", "victim@example.com", true
	})

	assert.Equal(t, "/?oidc_error=oidc_account_exists", h.callback(t, uuid.Nil, ""))
	assert.Nil(t, h.subjectOf(t, victim.Email))
}

func TestOIDCCallback_LoginFlowCannotLinkCurrentAccount(t *testing.T) {
	h := newOIDCLinkHarness(t)
	victim, session := h.newUser(t, "normal-login-flow@example.com")
	h.idp.Set(func(i *oidcfake.IdP) { i.Subject, i.Email = "different-idp", "other-account@example.com" })
	start := httptest.NewRecorder()
	_, err := h.ctrl.oidcProvider.Load().InitiateOIDCFlow(start, httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc", nil))
	require.NoError(t, err)
	u, err := url.Parse(start.Header().Get("Location"))
	require.NoError(t, err)
	h.idp.Set(func(i *oidcfake.IdP) { i.Nonce = u.Query().Get("nonce") })
	cb := httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc/callback?code=c&state="+url.QueryEscape(u.Query().Get("state")), nil)
	for _, c := range start.Result().Cookies() {
		if c.Value != "" {
			cb.AddCookie(c)
		}
	}
	cb.AddCookie(&http.Cookie{Name: cookieNameToken, Value: session})
	cb.AddCookie(&http.Cookie{Name: cookieNameRemember, Value: "false"})
	cb.AddCookie(&http.Cookie{Name: "oidc_link", Value: victim.ID.String()})
	rec := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCCallback()(rec, cb))
	require.Equal(t, http.StatusFound, rec.Code)
	require.NotContains(t, rec.Header().Get("Location"), "oidc_linked=1")
	require.Nil(t, h.subjectOf(t, victim.Email), "only a password-confirmed link flow may change this account")
}

func TestOIDCReconnectRestoresLogin(t *testing.T) {
	h := newOIDCLinkHarness(t)
	h.ctrl.oidcProvider.Store(nil)
	h.ctrl.oidcRetry = true
	h.ctrl.config.Auth.APIKeyPepper = "synthetic-oidc-flow-key"
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ready := h.ctrl.OIDCInitialized
	require.False(t, ready())
	h.ctrl.reconnectOIDC(ctx, time.Millisecond, time.Second)
	require.True(t, ready())
	start := httptest.NewRecorder()
	require.NoError(t, h.ctrl.HandleOIDCLogin()(start, httptest.NewRequest(http.MethodGet, "http://homebox.test/api/v1/users/login/oidc", nil)))
	require.NotEmpty(t, start.Header().Get("Location"))
}

func TestOIDCReconnectStopsOnInvalidConfigOrCancellation(t *testing.T) {
	h := newOIDCLinkHarness(t)
	h.ctrl.oidcProvider.Store(nil)
	h.ctrl.config.OIDC.ClientID = ""
	h.ctrl.initOIDCProvider()
	require.False(t, h.ctrl.oidcRetry)
	require.False(t, h.ctrl.OIDCInitialized())
	h.ctrl.config.OIDC.ClientID = "homebox"
	h.ctrl.oidcRetry = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, h.ctrl.RunOIDCReconnect(ctx))
	require.False(t, h.ctrl.OIDCInitialized())
}
