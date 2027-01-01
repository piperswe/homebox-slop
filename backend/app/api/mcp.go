package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

type homeboxOAuthAuthenticator struct {
	app *app
}

func (h homeboxOAuthAuthenticator) NewGrantSession(ctx context.Context, cookieToken string) (string, error) {
	usr, err := h.app.services.User.GetFullSessionUser(ctx, cookieToken)
	if err != nil {
		return "", err
	}
	token := hasher.GenerateToken()
	err = h.app.repos.AuthTokens.CreateGrantSession(ctx, repo.UserAuthTokenCreate{
		UserID:    usr.ID,
		TokenHash: token.Hash,
		ExpiresAt: time.Now().Add(oauth.GrantSessionTTL),
	}, hasher.HashToken(cookieToken))
	if err != nil {
		return "", err
	}
	return token.Raw, nil
}

func (h homeboxOAuthAuthenticator) RenewSession(ctx context.Context, token string) (bool, error) {
	_, ok, err := h.app.userSession(ctx, token)
	if err != nil || !ok {
		return false, err
	}
	return h.app.repos.AuthTokens.ExtendToken(ctx, hasher.HashToken(token), time.Now().Add(oauth.GrantSessionTTL))
}

func (h homeboxOAuthAuthenticator) SessionFromRequest(ctx context.Context, cookieToken string) (*oauth.SessionUser, bool) {
	if cookieToken == "" {
		return nil, false
	}
	usr, ok, err := h.app.userSession(ctx, cookieToken)
	if err != nil || !ok {
		return nil, false
	}
	return &oauth.SessionUser{
		UserID: usr.ID,
		Email:  usr.Email,
		Token:  cookieToken,
	}, true
}

// userSession resolves a full session token. It reports false for unknown or
// expired tokens and for attachment-scoped ones, which travel in URLs and a
// script-readable cookie and must grant nothing beyond reading attachments.
func (a *app) userSession(ctx context.Context, rawToken string) (repo.UserOut, bool, error) {
	usr, err := a.services.User.GetFullSessionUser(ctx, rawToken)
	if err != nil {
		if ent.IsNotFound(err) {
			err = nil
		}
		return repo.UserOut{}, false, err
	}
	return usr, true, nil
}

func (a *app) verifyMCPToken(ctx context.Context, rawToken string) (*mcp.AuthResult, error) {
	// 1. Session token
	usr, ok, err := a.userSession(ctx, rawToken)
	if err != nil {
		return nil, err
	}
	if ok {
		return &mcp.AuthResult{User: &usr}, nil
	}

	// 2. Workload identity federation token
	if strings.HasPrefix(rawToken, hasher.FederatedTokenPrefix) {
		fedUsr, credID, fedErr := a.repos.FederatedCreds.GetUserFromToken(ctx, hasher.HashAPIKey(rawToken))
		if fedErr != nil {
			if ent.IsNotFound(fedErr) {
				return nil, nil
			}
			return nil, fedErr
		}
		return &mcp.AuthResult{
			User:            &fedUsr,
			IsAPIKey:        true,
			FederatedCredID: credID,
		}, nil
	}

	// 3. Static API key
	keyUsr, keyID, keyErr := a.repos.APIKeys.GetUserFromToken(ctx, hasher.HashAPIKey(rawToken))
	if keyErr != nil {
		if ent.IsNotFound(keyErr) {
			return nil, nil
		}
		return nil, keyErr
	}
	if touchErr := a.repos.APIKeys.TouchLastUsed(ctx, keyID, time.Now()); touchErr != nil {
		log.Warn().Err(touchErr).Str("api_key.id", keyID.String()).Msg("failed to update api key last_used_at")
	}
	return &mcp.AuthResult{
		User:     &keyUsr,
		APIKeyID: keyID,
		IsAPIKey: true,
	}, nil
}

func (a *app) mcpBaseURL(r *http.Request) string {
	if raw := strings.TrimSpace(a.conf.MCP.PublicURL); raw != "" {
		return raw
	}
	return httputil.ConfiguredOriginURL(r, a.conf.Options.Hostname, a.conf.Options.TrustProxy)
}

func (a *app) mcpIsSecure(r *http.Request) bool {
	return httputil.IsSecureRequest(r, false, a.conf.Options.Hostname, a.conf.Options.TrustProxy)
}

func (a *app) mountMCPRoutes(r *chi.Mux, oidcInitialized func() bool) {
	if !a.conf.MCP.Enabled {
		return
	}

	base := a.conf.Web.AppBase
	webURL := strings.TrimRight(strings.TrimSpace(a.conf.MCP.PublicURL), "/")
	if hostname := strings.TrimSpace(a.conf.Options.Hostname); webURL == "" && strings.Contains(hostname, "://") {
		webURL = strings.TrimRight(hostname, "/")
	}

	provider := oauth.NewProvider(a.conf.Auth.APIKeyPepper)
	a.mcpOAuthProvider = provider

	oauth.MountRoutes(r, oauth.RouterOptions{
		AppBase:          base,
		ResourceName:     "HomeBox",
		AllowLocalLogin:  a.conf.Options.AllowLocalLogin,
		OIDCEnabled:      a.conf.OIDC.Enabled && oidcInitialized != nil,
		OIDCReady:        oidcInitialized,
		OIDCAutoRedirect: a.conf.OIDC.AutoRedirect,
		OIDCButtonText:   a.conf.OIDC.ButtonText,
		BaseURL:          a.mcpBaseURL,
		IsSecure:         a.mcpIsSecure,
		ReadSessionCookie: func(req *http.Request) string {
			cookies, err := v1.GetCookies(req)
			if err != nil || cookies == nil {
				return ""
			}
			return cookies.Token
		},
		ClientIP: a.mcpClientIP,
		Auth:     homeboxOAuthAuthenticator{app: a},
		Provider: provider,
	})

	var toolLimiter *mcpToolRateLimiter
	if a.conf.MCP.RateLimitEnabled && a.conf.MCP.RateLimitRPM > 0 && a.conf.MCP.RateLimitBurst > 0 {
		toolLimiter = newMCPToolRateLimiter(a.conf.MCP.RateLimitRPM, a.conf.MCP.RateLimitBurst)
	}

	maxUploadBytes := a.conf.Web.MaxUploadSize * 1024 * 1024
	if maxUploadBytes <= 0 {
		maxUploadBytes = 10 * 1024 * 1024
	}

	env := &tools.Env{
		Services: a.services,
		Repos:    a.repos,
		Config: tools.Config{
			Readonly:                 a.conf.MCP.Readonly,
			AppsEnabled:              a.conf.MCP.AppsEnabled,
			WebURL:                   webURL,
			AppBase:                  base,
			LabelBrandingText:        a.conf.MCP.LabelBrandingText,
			MaxBulkActionItems:       a.conf.MCP.MaxBulkActionItems,
			MaxUploadBytes:           maxUploadBytes,
			MaxInlineAttachmentBytes: a.conf.MCP.MaxInlineAttachmentBytes,
			CodemodeTimeoutSeconds:   a.conf.MCP.CodemodeTimeoutSeconds,
			CodemodeMaxCalls:         a.conf.MCP.CodemodeMaxCalls,
			CodemodeMaxLogBytes:      a.conf.MCP.CodemodeMaxLogBytes,
			CodemodeMaxResultBytes:   a.conf.MCP.CodemodeMaxResultBytes,
			AllowRegistration:        a.conf.Options.AllowRegistration,
			AllowLocalLogin:          a.conf.Options.AllowLocalLogin,
			Demo:                     a.conf.Demo,
			NotifierConfig:           &a.conf.Notifier,

			RegisterAttempt:     a.mcpRegisterAttempt,
			NotifierTestAttempt: a.mcpNotifierTestAttempt,
			ToolAttempt: func(ctx context.Context, _ string, _ bool) (time.Duration, error) {
				if toolLimiter == nil {
					return 0, nil
				}
				sc := services.NewContext(ctx)
				key := ""
				if sc.User != nil {
					key = "u:" + sc.UID.String()
				} else if ip, _ := ctx.Value(mcpClientIPKey{}).(string); ip != "" {
					key = "ip:" + ip
				} else {
					key = "global"
				}
				if retryAfter, ok := toolLimiter.allow(key, time.Now()); !ok {
					return retryAfter, errors.New("MCP tool rate limit exceeded; retry after backoff")
				}
				return 0, nil
			},
		},
	}

	handler := mcp.BuildHTTPHandler(mcp.ServerOptions{
		Env:            env,
		OAuthProvider:  provider,
		TokenVerifier:  a.verifyMCPToken,
		AppBase:        base,
		BodyLimitBytes: a.conf.MCP.BodyLimitBytes,
		BaseURL:        a.mcpBaseURL,
		IsSecure:       a.mcpIsSecure,
	})

	r.Handle(oauth.ResourcePath(base), http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := context.WithValue(req.Context(), mcpClientIPKey{}, a.mcpClientIP(req))
		handler.ServeHTTP(w, req.WithContext(ctx))
	}))
}

type mcpClientIPKey struct{}

func (a *app) mcpClientIP(r *http.Request) string {
	return extractClientIP(r, a.conf.Options.TrustProxy)
}

func (a *app) mcpRegisterAttempt(ctx context.Context) error {
	if a.registerLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return nil
	}
	ip, _ := ctx.Value(mcpClientIPKey{}).(string)
	if !a.registerLimiter.allow(ip) {
		return errors.New("rate limit exceeded")
	}
	return nil
}

func (a *app) mcpNotifierTestAttempt(ctx context.Context) error {
	if a.notifierTestLimiter == nil {
		return nil
	}
	ip, _ := ctx.Value(mcpClientIPKey{}).(string)
	if !a.notifierTestLimiter.allow(ip) {
		return errors.New("rate limit exceeded")
	}
	return nil
}

type mcpTokenBucket struct {
	tokens float64
	last   time.Time
}

const (
	maxMCPToolBuckets          = 16 * 1024
	mcpToolBucketIdle          = time.Minute
	mcpToolBucketSweepInterval = time.Minute
)

type mcpToolRateLimiter struct {
	mu sync.Mutex
	// Fixed-size digests avoid retaining variable-length proxy identity strings.
	buckets   map[[sha256.Size]byte]*mcpTokenBucket
	perSec    float64
	burst     float64
	nextSweep time.Time
}

func newMCPToolRateLimiter(rpm, burst int) *mcpToolRateLimiter {
	return &mcpToolRateLimiter{
		buckets: make(map[[sha256.Size]byte]*mcpTokenBucket),
		perSec:  float64(rpm) / 60.0,
		burst:   float64(burst),
	}
}

// sweepIdleLocked lazily evicts only idle buckets that have fully refilled.
// Dropping a partially refilled bucket would grant it extra quota. Sweep at
// most once per interval, even when many new identities arrive at capacity.
func (l *mcpToolRateLimiter) sweepIdleLocked(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	l.nextSweep = now.Add(mcpToolBucketSweepInterval)
	for key, b := range l.buckets {
		elapsed := now.Sub(b.last)
		if elapsed >= mcpToolBucketIdle && b.tokens+elapsed.Seconds()*l.perSec >= l.burst {
			delete(l.buckets, key)
		}
	}
}

func (l *mcpToolRateLimiter) allow(key string, now time.Time) (time.Duration, bool) {
	identity := sha256.Sum256([]byte(key))
	l.mu.Lock()
	defer l.mu.Unlock()

	l.sweepIdleLocked(now)
	b, ok := l.buckets[identity]
	if !ok {
		if len(l.buckets) >= maxMCPToolBuckets {
			// Fail closed for untracked identities rather than evict a live
			// bucket and let identity churn reset its quota. Existing keys
			// retain their normal budget. Retry after the next sweep.
			return max(time.Second, min(mcpToolBucketSweepInterval, l.nextSweep.Sub(now))), false
		}
		l.buckets[identity] = &mcpTokenBucket{tokens: l.burst - 1, last: now}
		return 0, true
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = min(l.burst, b.tokens+elapsed*l.perSec)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return 0, true
	}
	waitSec := (1 - b.tokens) / l.perSec
	return time.Duration(waitSec * float64(time.Second)), false
}
