package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search"

	"github.com/rs/zerolog/log"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/app/api/providers"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
	"github.com/sysadminsmedia/homebox/backend/pkgs/set"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func mwTracer() trace.Tracer {
	return otel.Tracer("middleware")
}

func recordMwSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

type tokenHasKey struct {
	key string
}

var hashedToken = tokenHasKey{key: "hashedToken"}

// allowQuerySessionToken marks routes that may receive a full session token via
// the access_token query parameter. See mwAllowQuerySessionToken.
var allowQuerySessionToken = tokenHasKey{key: "allowQuerySessionToken"}

// mwAllowQuerySessionToken lets mwAuthToken accept a session token from the
// access_token query parameter on this route. Use it only for WebSocket
// upgrades: browsers cannot set an Authorization header on a WebSocket, and
// non-cookie clients (and clients older than the Sec-WebSocket-Protocol auth)
// rely on the query parameter. It must run before mwAuthToken.
func (a *app) mwAllowQuerySessionToken(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), allowQuerySessionToken, true)))
	})
}

type RoleMode int

const (
	RoleModeOr  RoleMode = 0
	RoleModeAnd RoleMode = 1
)

// mwRoles is a middleware that will validate the required roles are met. All roles
// are required to be met for the request to be allowed. If the user does not have
// the required roles, a 403 Forbidden will be returned.
//
// WARNING: This middleware _MUST_ be called after mwAuthToken or else it will panic
func (a *app) mwRoles(rm RoleMode, required ...string) errchain.Middleware {
	return func(next errchain.Handler) errchain.Handler {
		return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			spanCtx, span := mwTracer().Start(r.Context(), "middleware.mwRoles",
				trace.WithAttributes(
					attribute.Int("roles.required.count", len(required)),
					attribute.StringSlice("roles.required", required),
					attribute.Int("roles.mode", int(rm)),
				))
			defer span.End()

			maybeToken := spanCtx.Value(hashedToken)
			if maybeToken == nil {
				panic("mwRoles: token not found in context, you must call mwAuthToken before mwRoles")
			}

			token := maybeToken.(string)

			// API keys grant the same access as the owning user. They live
			// outside the auth_roles table, so we synthesize the "user" role
			// here rather than querying the DB.
			var roles *set.Set[string]
			if services.IsAPIKeyAuth(spanCtx) {
				s := set.New("user")
				roles = &s
				span.SetAttributes(attribute.Bool("roles.api_key", true))
			} else {
				r, err := a.repos.AuthTokens.GetRoles(spanCtx, token)
				if err != nil {
					recordMwSpanError(span, err)
					return err
				}
				roles = r
			}
			span.SetAttributes(attribute.Int("roles.actual.count", roles.Len()))

		outer:
			switch rm {
			case RoleModeOr:
				for _, role := range required {
					if roles.Contains(role) {
						span.SetAttributes(attribute.String("roles.outcome", "ok_or"))
						break outer
					}
				}
				span.SetAttributes(attribute.String("roles.outcome", "forbidden_or"))
				return validate.NewRequestError(errors.New("Forbidden"), http.StatusForbidden)
			case RoleModeAnd:
				for _, req := range required {
					if !roles.Contains(req) {
						span.SetAttributes(
							attribute.String("roles.outcome", "forbidden_and"),
							attribute.String("roles.missing", req),
						)
						return validate.NewRequestError(errors.New("Unauthorized"), http.StatusForbidden)
					}
				}
				span.SetAttributes(attribute.String("roles.outcome", "ok_and"))
			}

			return next.ServeHTTP(w, r.WithContext(spanCtx))
		})
	}
}

type KeyFunc func(r *http.Request) (string, error)

func getQuery(r *http.Request) (string, error) {
	token := r.URL.Query().Get("access_token")
	if token == "" {
		return "", errors.New("access_token query is required")
	}

	return token, nil
}

func getWebSocketProtocolToken(r *http.Request) (string, error) {
	raw := r.Header.Get("Sec-WebSocket-Protocol")
	if raw == "" {
		return "", errors.New("websocket protocol token is required")
	}

	parts := strings.Split(raw, ",")
	if len(parts) < 2 {
		return "", errors.New("websocket protocol token is required")
	}

	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", errors.New("websocket protocol token is required")
	}

	return token, nil
}

// mwAuthToken is a middleware that will check the database for a stateful token
// and attach it's user to the request context, or return an appropriate error.
// Authorization support is by token via Headers or Query Parameter. The query
// parameter only accepts attachment-scoped tokens; session tokens are rejected
// unless the route opts in with mwAllowQuerySessionToken, and API keys are
// never accepted that way.
//
// Example:
//   - header = "Bearer 1234567890"
//   - query = "?access_token=<attachment token>"
func (a *app) mwAuthToken(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := mwTracer().Start(r.Context(), "middleware.mwAuthToken",
			trace.WithAttributes(
				attribute.String("http.method", r.Method),
			))
		defer span.End()

		var requestToken string
		tokenSource := "none"

		headers := r.Header.Values("Authorization")
		if len(headers) != 0 {
			if len(headers) == 1 {
				requestToken = oauth.ExtractBearerToken(headers[0])
			}
			if requestToken == "" {
				span.SetAttributes(attribute.String("auth.outcome", "invalid_header"))
				return validate.NewRequestError(errors.New("valid authorization token is required"), http.StatusUnauthorized)
			}
			tokenSource = "bearer"
		} else {
			cookies, _ := v1.GetCookies(r)
			if cookies != nil {
				requestToken = cookies.Token
				tokenSource = "cookie"
			}
		}

		if requestToken == "" {
			keyFuncs := [...]struct {
				name string
				fn   KeyFunc
			}{
				{"ws_protocol", getWebSocketProtocolToken},
				{"query", getQuery},
			}

			for _, kf := range keyFuncs {
				token, err := kf.fn(r)
				if err == nil {
					requestToken = token
					tokenSource = kf.name
					break
				}
			}
		}

		span.SetAttributes(
			attribute.String("auth.token.source", tokenSource),
			attribute.Bool("auth.token.present", requestToken != ""),
		)

		if requestToken == "" {
			span.SetAttributes(attribute.String("auth.outcome", "no_token"))
			return validate.NewRequestError(errors.New("authorization header or query is required"), http.StatusUnauthorized)
		}

		span.SetAttributes(
			attribute.Bool("auth.token.had_bearer_prefix", tokenSource == "bearer"),
			attribute.Int("auth.token.length", len(requestToken)),
		)

		r = r.WithContext(context.WithValue(spanCtx, hashedToken, requestToken))

		usr, err := a.services.User.GetSelf(r.Context(), requestToken)
		if err != nil && !ent.IsNotFound(err) {
			recordMwSpanError(span, err)
			span.SetAttributes(attribute.String("auth.outcome", "lookup_error"))
			return err
		}

		// Query-string tokens end up in browser history, proxy logs, and shared
		// links, so they are only accepted for the attachment-scoped token the
		// frontend embeds in <img>/download URLs. Full session tokens must be
		// sent via cookie or the Authorization header, except on routes that
		// opt in with mwAllowQuerySessionToken (WebSocket upgrades).
		if err == nil && tokenSource == "query" && r.Context().Value(allowQuerySessionToken) == nil {
			roles, rolesErr := a.repos.AuthTokens.GetRoles(r.Context(), requestToken)
			if rolesErr != nil {
				recordMwSpanError(span, rolesErr)
				span.SetAttributes(attribute.String("auth.outcome", "lookup_error"))
				return rolesErr
			}
			if roles.Contains(authroles.RoleUser.String()) {
				span.SetAttributes(attribute.String("auth.outcome", "session_token_in_query"))
				return validate.NewRequestError(errors.New("session tokens are not accepted in the query string"), http.StatusUnauthorized)
			}
		}

		var staticKeyID uuid.UUID
		if err != nil {
			// Session-token lookup missed. API keys are only accepted via the
			// Authorization header — never via cookies or query params, since
			// those paths leak credentials into logs, browser history, and
			// referer headers. Reject without consulting the api_keys table.
			if tokenSource != "bearer" {
				span.SetAttributes(attribute.String("auth.outcome", "token_not_found"))
				return validate.NewRequestError(errors.New("valid authorization token is required"), http.StatusUnauthorized)
			}

			// Tokens issued by workload identity federation carry their own
			// prefix and live in their own table. They get API-key access,
			// minus the account routes guarded by mwDenyWorkloadIdentity.
			if strings.HasPrefix(requestToken, hasher.FederatedTokenPrefix) {
				fedUsr, credID, fedErr := a.repos.FederatedCreds.GetUserFromToken(r.Context(), hasher.HashAPIKey(requestToken))
				if fedErr != nil {
					if ent.IsNotFound(fedErr) {
						span.SetAttributes(attribute.String("auth.outcome", "token_not_found"))
						return validate.NewRequestError(errors.New("valid authorization token is required"), http.StatusUnauthorized)
					}
					recordMwSpanError(span, fedErr)
					span.SetAttributes(attribute.String("auth.outcome", "lookup_error"))
					return fedErr
				}

				span.SetAttributes(
					attribute.String("auth.outcome", "authenticated"),
					attribute.String("auth.method", "workload_identity"),
					attribute.String("federated_credential.id", credID.String()),
					attribute.String("user.id", fedUsr.ID.String()),
				)
				ctxOut := services.SetUserCtx(r.Context(), &fedUsr, requestToken)
				ctxOut = services.SetAPIKeyAuth(ctxOut)
				ctxOut = services.SetWorkloadIdentityAuth(ctxOut, credID)
				return next.ServeHTTP(w, r.WithContext(ctxOut))
			}

			tokenHash := hasher.HashAPIKey(requestToken)
			keyUsr, keyID, keyErr := a.repos.APIKeys.GetUserFromToken(r.Context(), tokenHash)
			if keyErr != nil {
				if ent.IsNotFound(keyErr) {
					span.SetAttributes(attribute.String("auth.outcome", "token_not_found"))
					return validate.NewRequestError(errors.New("valid authorization token is required"), http.StatusUnauthorized)
				}
				recordMwSpanError(span, keyErr)
				span.SetAttributes(attribute.String("auth.outcome", "lookup_error"))
				return keyErr
			}
			usr = keyUsr
			staticKeyID = keyID

			// Best-effort last_used_at update; failure must not break the
			// request, but we want it surfaced in logs.
			if touchErr := a.repos.APIKeys.TouchLastUsed(r.Context(), keyID, time.Now()); touchErr != nil {
				log.Warn().Err(touchErr).Str("api_key.id", keyID.String()).Msg("failed to update api key last_used_at")
			}
		}

		span.SetAttributes(
			attribute.String("auth.outcome", "authenticated"),
			attribute.String("auth.method", map[bool]string{true: "api_key", false: "session"}[staticKeyID != uuid.Nil]),
			attribute.String("user.id", usr.ID.String()),
			attribute.String("user.default_group_id", usr.DefaultGroupID.String()),
			attribute.Int("user.groups.count", len(usr.GroupIDs)),
			attribute.Bool("user.is_superuser", usr.IsSuperuser),
		)

		ctxOut := services.SetUserCtx(r.Context(), &usr, requestToken)
		if staticKeyID != uuid.Nil {
			ctxOut = services.SetStaticAPIKeyAuth(ctxOut, staticKeyID)
		}
		r = r.WithContext(ctxOut)
		return next.ServeHTTP(w, r)
	})
}

// mwDenyWorkloadIdentity refuses requests authenticated through workload
// identity federation. Use it on routes that read or change the account,
// create or manage credentials or sessions, manage notifier credentials, or
// manage collection membership: a workload acting as a user may work with
// inventory data, but must not be able to recover reusable credentials or take
// over the account.
//
// WARNING: This middleware _MUST_ be called after mwAuthToken.
func (a *app) mwDenyWorkloadIdentity(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		if services.IsWorkloadIdentityAuth(r.Context()) {
			return validate.NewRequestError(errors.New("this action is not available to workload identity tokens"), http.StatusForbidden)
		}
		return next.ServeHTTP(w, r)
	})
}

// mwRequireInteractiveSession refuses API keys (and workload identity tokens,
// which also set IsAPIKeyAuth). Sensitive credential management requires a
// genuine unexpired RoleUser session cookie or token.
//
// WARNING: This middleware _MUST_ be called after mwAuthToken.
func (a *app) mwRequireInteractiveSession(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		if services.IsAPIKeyAuth(r.Context()) || services.IsWorkloadIdentityAuth(r.Context()) {
			return validate.NewRequestError(errors.New("an interactive session is required"), http.StatusForbidden)
		}
		return next.ServeHTTP(w, r)
	})
}

func (a *app) mwCSRFOriginCheck(requireJSON bool) errchain.Middleware {
	originFn := func(r *http.Request) string {
		return httputil.CanonicalRequestOrigin(r, a.conf.Options.Hostname, a.conf.Options.TrustProxy)
	}
	return func(next errchain.Handler) errchain.Handler {
		return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			if !mid.CheckSameOrigin(w, r, originFn, requireJSON) {
				return nil
			}
			return next.ServeHTTP(w, r)
		})
	}
}

func (a *app) mwPasskeyLoginBeginLimit(next errchain.Handler) errchain.Handler {
	if a.passkeyLoginBeginLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return next
	}
	return a.passkeyLoginBeginLimiter.middleware(next)
}

func (a *app) mwPasskeyRegBeginLimit(next errchain.Handler) errchain.Handler {
	if a.passkeyRegBeginLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return next
	}
	return a.passkeyRegBeginLimiter.middleware(next)
}

// mwTenant is a middleware that will parse the X-Tenant header and validate the user has access
// to the requested tenant. If no header is provided, the user's default group is used.
//
// WARNING: This middleware _MUST_ be called after mwAuthToken
func (a *app) mwTenant(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := mwTracer().Start(r.Context(), "middleware.mwTenant")
		defer span.End()

		user := services.UseUserCtx(spanCtx)
		if user == nil {
			err := errors.New("user context not found")
			recordMwSpanError(span, err)
			span.SetAttributes(attribute.String("tenant.outcome", "no_user_ctx"))
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		tenantID := user.DefaultGroupID
		tenantSource := "default"

		tenantHeader := r.Header.Get("X-Tenant")
		if tenantHeader == "" {
			tenantHeader = r.URL.Query().Get("tenant")
			if tenantHeader != "" {
				tenantSource = "query"
			}
		} else {
			tenantSource = "header"
		}

		if tenantHeader != "" {
			parsedTenantID, err := uuid.Parse(tenantHeader)
			if err != nil {
				recordMwSpanError(span, err)
				span.SetAttributes(
					attribute.String("tenant.outcome", "parse_failed"),
					attribute.String("tenant.source", tenantSource),
				)
				return validate.NewRequestError(errors.New("invalid X-Tenant header format"), http.StatusBadRequest)
			}

			tenantID = parsedTenantID
		}

		hasAccess := false
		for _, gid := range user.GroupIDs {
			if gid == tenantID {
				hasAccess = true
				break
			}
		}

		span.SetAttributes(
			attribute.String("user.id", user.ID.String()),
			attribute.String("tenant.id", tenantID.String()),
			attribute.String("tenant.source", tenantSource),
			attribute.Int("user.groups.count", len(user.GroupIDs)),
			attribute.Bool("tenant.has_access", hasAccess),
		)

		if !hasAccess {
			span.SetAttributes(attribute.String("tenant.outcome", "forbidden"))
			w.Header().Set("X-HB-Tenant-Denied", tenantID.String())
			return validate.NewRequestError(errors.New("user does not have access to the requested tenant"), http.StatusForbidden)
		}

		span.SetAttributes(attribute.String("tenant.outcome", "ok"))
		r = r.WithContext(services.SetTenantCtx(search.WithPrincipal(spanCtx, user.ID), tenantID))
		return next.ServeHTTP(w, r)
	})
}

// mwGroupOwner rejects requests from users who are not the owner of the tenant
// group they are acting on. Membership in a group is enough to read and mutate
// its inventory, but collection administration — renaming it, minting or
// revoking invitations, removing members, deleting the whole collection — is
// reserved for the owner. Without this, any invited member could take over or
// destroy a shared collection.
//
// WARNING: This middleware _MUST_ be called after mwAuthToken and mwTenant.
func (a *app) mwGroupOwner(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := mwTracer().Start(r.Context(), "middleware.mwGroupOwner")
		defer span.End()

		auth := services.NewContext(spanCtx)
		if auth.User == nil {
			err := errors.New("user context not found")
			recordMwSpanError(span, err)
			span.SetAttributes(attribute.String("owner.outcome", "no_user_ctx"))
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		isOwner, err := a.repos.Groups.IsOwnerOf(spanCtx, auth.UID, auth.GID)
		if err != nil {
			recordMwSpanError(span, err)
			span.SetAttributes(attribute.String("owner.outcome", "lookup_error"))
			return err
		}

		span.SetAttributes(
			attribute.String("user.id", auth.UID.String()),
			attribute.String("tenant.id", auth.GID.String()),
			attribute.Bool("group.is_owner", isOwner),
		)

		if !isOwner {
			span.SetAttributes(attribute.String("owner.outcome", "forbidden"))
			return validate.NewRequestError(services.ErrNotGroupOwner, http.StatusForbidden)
		}

		span.SetAttributes(attribute.String("owner.outcome", "ok"))
		return next.ServeHTTP(w, r.WithContext(spanCtx))
	})
}

// authRateLimiter tracks authentication attempts per client and applies a backoff when limits are exceeded.
type authRateLimiter struct {
	cfg         config.AuthRateLimit
	mu          sync.Mutex
	state       map[string]*authAttempt
	nowFn       func() time.Time
	stopCleanup chan struct{}
	stopOnce    sync.Once
}

// authAttempt struct represents the state of authentication attempts for a client.
type authAttempt struct {
	attempts    int
	lastAttempt time.Time
	lockedUntil time.Time
}

// newAuthRateLimiter creates a new authRateLimiter instance.
func newAuthRateLimiter(cfg config.AuthRateLimit) *authRateLimiter {
	// Sanity defaults to avoid zero values creating odd behavior.
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 5
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 2 * time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 2 * time.Minute
	}
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}

	limiter := &authRateLimiter{
		cfg:         cfg,
		state:       make(map[string]*authAttempt),
		nowFn:       time.Now,
		stopCleanup: make(chan struct{}),
	}

	// Start background cleanup goroutine
	go limiter.cleanupLoop()

	return limiter
}

// cleanupLoop periodically removes stale entries from the state map.
func (l *authRateLimiter) cleanupLoop() {
	// Run cleanup every window period (or at least every 5 minutes)
	cleanupInterval := l.cfg.Window
	if cleanupInterval > 5*time.Minute {
		cleanupInterval = 5 * time.Minute
	}

	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			l.cleanup()
		case <-l.stopCleanup:
			return
		}
	}
}

// cleanup removes stale entries that are outside the window.
func (l *authRateLimiter) cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.nowFn()
	for key, attempt := range l.state {
		// Remove entries that are:
		// 1. Outside the window AND
		// 2. No longer locked (or lock has expired)
		if now.Sub(attempt.lastAttempt) > l.cfg.Window && now.After(attempt.lockedUntil) {
			delete(l.state, key)
		}
	}
}

// Stop gracefully stops the cleanup goroutine.
func (l *authRateLimiter) Stop() {
	l.stopOnce.Do(func() {
		close(l.stopCleanup)
	})
}

// mwAuthRateLimit enforces request throttling for authentication endpoints with an exponential backoff.
func (a *app) mwAuthRateLimit(next errchain.Handler) errchain.Handler {
	return a.authThrottle(next, false)
}

// Recovery and callback routes can deliberately return a generic successful
// response without authenticating anyone. Count every request there.
func (a *app) mwAuthAttemptRateLimit(next errchain.Handler) errchain.Handler {
	return a.authThrottle(next, true)
}

func (a *app) authThrottle(next errchain.Handler, countEveryRequest bool) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := mwTracer().Start(r.Context(), "middleware.mwAuthRateLimit")
		defer span.End()
		r = r.WithContext(spanCtx)
		limiter := a.authLimiter
		if limiter == nil || !limiter.cfg.Enabled {
			span.SetAttributes(attribute.String("rate_limit.outcome", "disabled"))
			return next.ServeHTTP(w, r)
		}

		baseKey := limiter.keyForRequest(r, a.conf.Options.TrustProxy)
		key := baseKey
		var identity string
		if !countEveryRequest {
			if r.Method == http.MethodPost && strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/users/login") {
				r, identity = providers.PrepareLoginForm(r)
				identity = strings.ToLower(strings.TrimSpace(identity))
			} else if actor := services.UseUserCtx(r.Context()); actor != nil {
				identity = actor.ID.String()
			}
		}

		// Per-account failures must not be cleared by a different account's
		// success. The broader IP guard limits password spraying across names;
		// it has a higher allowance and never clears on successful login.
		sprayKey := ""
		if identity != "" {
			key += "|account:" + string(hasher.HashToken(identity))
			sprayKey = baseKey + "|spray"
		}
		now := limiter.nowFn()
		keys := []string{key}
		if sprayKey != "" {
			keys = append(keys, sprayKey)
		}
		for _, candidate := range keys {
			if retryAfter, allowed := limiter.shouldAllow(candidate, now); !allowed {
				seconds := int((retryAfter + time.Second - 1) / time.Second)
				span.SetAttributes(
					attribute.String("rate_limit.outcome", "blocked"),
					attribute.Int("rate_limit.retry_after_seconds", seconds),
				)
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
				return validate.NewRequestError(errors.New("too many authentication attempts"), http.StatusTooManyRequests)
			}
		}

		if countEveryRequest {
			limiter.record(key, now, false)
			return next.ServeHTTP(w, r)
		}

		err := next.ServeHTTP(w, r)
		now = limiter.nowFn()
		if err != nil {
			limiter.record(key, now, false)
			if sprayKey != "" {
				limiter.recordSprayFailure(sprayKey, now)
			}
		} else if identity != "" {
			limiter.record(key, now, true)
		}
		span.SetAttributes(
			attribute.String("rate_limit.outcome", "allowed"),
			attribute.Bool("rate_limit.request_succeeded", err == nil),
		)
		return err
	})
}

// mwRegisterRateLimit caps registration attempts per client, successful or not.
// Each registration runs a full Argon2id hash and creates a user and group, so
// unlike login it must be throttled even when every request succeeds. It is
// turned off together with the other auth limits via auth.rate_limit.enabled.
func (a *app) mwRegisterRateLimit(next errchain.Handler) errchain.Handler {
	if a.registerLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return next
	}
	return a.registerLimiter.middleware(next)
}

// mwPublicContactRateLimit caps the unauthenticated contact lookup, and is
// turned off together with the auth limits.
func (a *app) mwPublicContactRateLimit(next errchain.Handler) errchain.Handler {
	if a.publicContactLimiter == nil || !a.conf.Auth.RateLimit.Enabled {
		return next
	}
	return a.publicContactLimiter.middleware(next)
}

// shouldAllow checks if the client should be allowed to authenticate based on the configured rate limit.
func (l *authRateLimiter) shouldAllow(key string, now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	attempt, ok := l.state[key]
	if !ok {
		return 0, true
	}
	if now.Before(attempt.lockedUntil) {
		return attempt.lockedUntil.Sub(now), false
	}
	if now.Sub(attempt.lastAttempt) > l.cfg.Window {
		delete(l.state, key)
	}
	return 0, true
}

func (l *authRateLimiter) record(key string, now time.Time, success bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if success {
		// A successful in-flight request must not clear a lockout imposed by
		// concurrent failures.
		if attempt := l.state[key]; attempt == nil || !now.Before(attempt.lockedUntil) {
			delete(l.state, key)
		}
		return
	}
	l.recordFailureLocked(key, now, l.cfg.MaxAttempts)
}

func (l *authRateLimiter) recordSprayFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	const sprayMultiplier = 5
	maxAttempts := l.cfg.MaxAttempts
	if maxAttempts <= int(^uint(0)>>1)/sprayMultiplier {
		maxAttempts *= sprayMultiplier
	}
	l.recordFailureLocked(key, now, maxAttempts)
}

func (l *authRateLimiter) recordFailureLocked(key string, now time.Time, maxAttempts int) {
	attempt, ok := l.state[key]
	if !ok {
		attempt = &authAttempt{}
		l.state[key] = attempt
	}

	if !now.Before(attempt.lockedUntil) && now.Sub(attempt.lastAttempt) > l.cfg.Window {
		attempt.attempts = 0
		attempt.lockedUntil = time.Time{}
	}

	attempt.attempts++
	attempt.lastAttempt = now

	if attempt.attempts >= maxAttempts {
		over := attempt.attempts - maxAttempts
		delay := min(l.cfg.BaseBackoff, l.cfg.MaxBackoff)
		for i := 0; i < over && delay < l.cfg.MaxBackoff; i++ {
			if delay >= l.cfg.MaxBackoff/2 {
				delay = l.cfg.MaxBackoff
				break
			}
			delay *= 2
		}
		attempt.lockedUntil = now.Add(delay)
	}
}

// extractClientIP extracts the client IP from the request.
// It only uses proxy headers (X-Real-IP, X-Forwarded-For) if trustProxy is enabled.
func extractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return ip
		}

		if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
			parts := strings.Split(ip, ",")
			return strings.TrimSpace(parts[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}

	return r.RemoteAddr
}

// keyForRequest returns a unique key for the given request. Trailing slashes are
// dropped because the router serves both forms, which must share one counter.
func (l *authRateLimiter) keyForRequest(r *http.Request, trustProxy bool) string {
	return extractClientIP(r, trustProxy) + "|" + strings.TrimRight(r.URL.Path, "/")
}

// simpleRateLimiter provides token bucket rate limiting per client IP.
type simpleRateLimiter struct {
	mu          sync.Mutex
	limiters    map[string]*rateLimiterEntry
	rate        int           // requests allowed
	window      time.Duration // time window
	trustProxy  bool          // whether to trust proxy headers
	stopCleanup chan struct{}
	stopOnce    sync.Once
}

type rateLimiterEntry struct {
	tokens     int
	lastRefill time.Time
}

// newSimpleRateLimiter creates a new rate limiter with the specified rate and window.
func newSimpleRateLimiter(rate int, window time.Duration, trustProxy bool) *simpleRateLimiter {
	rl := &simpleRateLimiter{
		limiters:    make(map[string]*rateLimiterEntry),
		rate:        rate,
		window:      window,
		trustProxy:  trustProxy,
		stopCleanup: make(chan struct{}),
	}

	// Start background cleanup goroutine
	go rl.cleanupLoop()

	return rl
}

// cleanupLoop periodically removes stale entries from the limiters map.
func (rl *simpleRateLimiter) cleanupLoop() {
	// Run cleanup every 2x the window period (or at least every 5 minutes)
	cleanupInterval := rl.window * 2
	if cleanupInterval < 5*time.Minute {
		cleanupInterval = 5 * time.Minute
	}

	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			rl.cleanup()
		case <-rl.stopCleanup:
			return
		}
	}
}

// cleanup removes stale entries that haven't been accessed recently.
func (rl *simpleRateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	// Remove entries that haven't been accessed in 2x the window period
	staleThreshold := rl.window * 2

	for key, entry := range rl.limiters {
		if now.Sub(entry.lastRefill) > staleThreshold {
			delete(rl.limiters, key)
		}
	}
}

// Stop gracefully stops the cleanup goroutine.
func (rl *simpleRateLimiter) Stop() {
	rl.stopOnce.Do(func() {
		close(rl.stopCleanup)
	})
}

// allow checks if the request should be allowed based on the rate limit.
func (rl *simpleRateLimiter) allow(clientIP string) bool {
	allowed, _ := rl.allowWithRetry(clientIP, time.Now())
	return allowed
}

func (rl *simpleRateLimiter) allowWithRetry(clientIP string, now time.Time) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, exists := rl.limiters[clientIP]

	if !exists {
		// First request from this IP
		rl.limiters[clientIP] = &rateLimiterEntry{
			tokens:     rl.rate - 1,
			lastRefill: now,
		}
		return true, 0
	}

	// Refill tokens based on elapsed time
	elapsed := now.Sub(entry.lastRefill)
	if elapsed >= rl.window {
		// Full refill
		entry.tokens = rl.rate - 1
		entry.lastRefill = now
		return true, 0
	}

	// Check if tokens are available
	if entry.tokens > 0 {
		entry.tokens--
		return true, 0
	}

	return false, rl.window - elapsed
}

// getClientIP extracts the client IP from the request.
// It only uses proxy headers (X-Real-IP, X-Forwarded-For) if trustProxy is enabled.
func (rl *simpleRateLimiter) getClientIP(r *http.Request, trustProxy bool) string {
	return extractClientIP(r, trustProxy)
}

// middleware wraps the rate limiter as an errchain middleware.
func (rl *simpleRateLimiter) middleware(next errchain.Handler) errchain.Handler {
	return errchain.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		clientIP := rl.getClientIP(r, rl.trustProxy)

		if allowed, retry := rl.allowWithRetry(clientIP, time.Now()); !allowed {
			seconds := max(1, int((retry+time.Second-1)/time.Second))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			return validate.NewRequestError(errors.New("rate limit exceeded"), http.StatusTooManyRequests)
		}

		return next.ServeHTTP(w, r)
	})
}
