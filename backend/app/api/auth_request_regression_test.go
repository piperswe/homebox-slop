package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const testRememberCookie = "hb.auth.remember"
const testRememberCookieFalse = "false"

const testSessionCookie = "hb.auth.token"

func TestAuthRefreshPreservesRememberedSessionAndResponse(t *testing.T) {
	a, router, _, _ := newFullPasskeyTestRouter(t, nil)
	for _, tc := range []struct {
		name       string
		remembered bool
		cookie     string
		lifetime   time.Duration
	}{
		{name: "short with stale remember cookie", cookie: "true", lifetime: 7 * 24 * time.Hour},
		{name: "remembered with stale cookie", remembered: true, cookie: testRememberCookieFalse, lifetime: 28 * 24 * time.Hour},
		{name: "remembered bearer without cookie", remembered: true, lifetime: 28 * 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, err := a.services.User.Login(t.Context(), "auth-test@example.com", "correct horse battery staple", tc.remembered)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/users/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+old.Raw)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: testSessionCookie, Value: old.Raw})
				req.AddCookie(&http.Cookie{Name: testRememberCookie, Value: tc.cookie})
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			var refreshed v1.TokenResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &refreshed))
			require.True(t, strings.HasPrefix(refreshed.Token, "Bearer "))
			require.NotEqual(t, "Bearer "+old.Raw, refreshed.Token)
			require.NotEmpty(t, refreshed.AttachmentToken)
			require.WithinDuration(t, time.Now().Add(tc.lifetime), refreshed.ExpiresAt, 5*time.Second)
			require.NotContains(t, rec.Body.String(), `"raw"`)
			require.NotContains(t, rec.Body.String(), `"remembered"`)
			var remember string
			for _, cookie := range rec.Result().Cookies() {
				if cookie.Name == testRememberCookie {
					remember = cookie.Value
				}
			}
			require.Equal(t, tc.remembered, remember == "true")
			require.NotEmpty(t, remember)
		})
	}
}

func TestExplicitBearerTakesPrecedenceOverSessionCookie(t *testing.T) {
	a, router, cookie, _ := newFullPasskeyTestRouter(t, nil)
	other, err := a.services.User.RegisterUser(t.Context(), services.UserRegistration{
		Name: "Other account", Email: "other@example.com", Password: "other account password",
	})
	require.NoError(t, err)
	bearer, err := a.services.User.Login(t.Context(), other.Email, "other account password", false)
	require.NoError(t, err)

	for _, tc := range []struct {
		name         string
		cookie       string
		headers      []string
		wantStatus   int
		wantIdentity string
	}{
		{name: "explicit bearer with valid cookie", cookie: cookie.Raw, headers: []string{"bearer " + bearer.Raw}, wantStatus: http.StatusOK, wantIdentity: other.Email},
		{name: "explicit bearer with stale cookie", cookie: "stale", headers: []string{"Bearer " + bearer.Raw}, wantStatus: http.StatusOK, wantIdentity: other.Email},
		{name: "valid cookie on its own", cookie: cookie.Raw, wantStatus: http.StatusOK, wantIdentity: "auth-test@example.com"},
		{name: "raw token", cookie: cookie.Raw, headers: []string{bearer.Raw}, wantStatus: http.StatusUnauthorized},
		{name: "invalid bearer", cookie: cookie.Raw, headers: []string{"Bearer stale"}, wantStatus: http.StatusUnauthorized},
		{name: "empty header", cookie: cookie.Raw, headers: []string{""}, wantStatus: http.StatusUnauthorized},
		{name: "ambiguous headers", cookie: cookie.Raw, headers: []string{"Bearer " + bearer.Raw, "Bearer " + cookie.Raw}, wantStatus: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/users/self", nil)
			req.Header["Authorization"] = tc.headers
			req.AddCookie(&http.Cookie{Name: testSessionCookie, Value: tc.cookie})
			req.AddCookie(&http.Cookie{Name: testRememberCookie, Value: testRememberCookieFalse})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			if tc.wantIdentity != "" {
				var self struct{ Item struct{ Email string } }
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &self))
				require.Equal(t, tc.wantIdentity, self.Item.Email)
			}
		})
	}
}

func TestAuthQueryDecodesExactlyOnce(t *testing.T) {
	for encoded, decoded := range map[string]string{"a%2Bb": "a+b", "100%25": "100%", "a+b": "a b"} {
		req := httptest.NewRequest(http.MethodGet, "/?access_token="+encoded, nil)
		token, err := getQuery(req)
		require.NoError(t, err)
		require.Equal(t, decoded, token)
	}
}

func TestWebSocketEventsApplySameOriginPolicy(t *testing.T) {
	_, router, tokens, _ := newFullPasskeyTestRouter(t, nil)
	server := httptest.NewServer(router)
	defer server.Close()
	for _, tc := range []struct {
		origin, fetchSite string
		status            int
	}{
		{origin: "http://localhost:7745", status: http.StatusSwitchingProtocols},
		{status: http.StatusSwitchingProtocols},
		{origin: "https://foreign.example", status: http.StatusForbidden},
		{origin: "http://localhost:7745", fetchSite: "cross-site", status: http.StatusForbidden},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/ws/events", nil)
		require.NoError(t, err)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		req.Header.Set("Sec-WebSocket-Protocol", "hb-auth, "+tokens.AttachmentToken)
		req.AddCookie(&http.Cookie{Name: testSessionCookie, Value: tokens.Raw})
		req.AddCookie(&http.Cookie{Name: testRememberCookie, Value: testRememberCookieFalse})
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.fetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
		}
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		require.Equal(t, tc.status, res.StatusCode)
		if res.StatusCode == http.StatusSwitchingProtocols {
			require.Equal(t, "hb-auth", res.Header.Get("Sec-WebSocket-Protocol"))
		}
	}
}

func TestAuthLockoutThresholdAndWindow(t *testing.T) {
	cfg := config.AuthRateLimit{Enabled: true, MaxAttempts: 2, Window: time.Second, BaseBackoff: 3 * time.Second, MaxBackoff: time.Minute}
	limiter := newAuthRateLimiter(cfg)
	t.Cleanup(limiter.Stop)
	now := limiter.nowFn()
	limiter.record("account", now, false)
	_, allowed := limiter.shouldAllow("account", now)
	require.True(t, allowed)
	limiter.record("account", now, false)
	d, allowed := limiter.shouldAllow("account", now)
	require.False(t, allowed, "the configured attempt boundary locks immediately")
	require.Equal(t, cfg.BaseBackoff, d)
	limiter.record("account", now, true) // in-flight success cannot clear an established lockout
	d, allowed = limiter.shouldAllow("account", now.Add(2*time.Second))
	require.False(t, allowed, "a lockout is not cleared by the shorter observation window")
	require.Equal(t, time.Second, d)
	_, allowed = limiter.shouldAllow("account", now.Add(3*time.Second))
	require.True(t, allowed)
}

func TestLocalLoginIdentityAndParameterizedMediaTypes(t *testing.T) {
	a, router, tokens, _ := newFullPasskeyTestRouter(t, func(cfg *config.Config) {
		cfg.Auth.RateLimit.MaxAttempts = 2
		cfg.Auth.RateLimit.BaseBackoff = time.Minute
		cfg.Auth.RateLimit.MaxBackoff = time.Minute
	})
	_, err := a.services.User.RegisterUser(context.Background(), services.UserRegistration{
		Name: "Other account", Email: "other@example.com", Password: "other account password",
	})
	require.NoError(t, err)

	call := func(body, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/login", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	invalid := `{"username":"auth-test@example.com","password":"wrong"}`
	require.Equal(t, http.StatusUnauthorized, call(invalid, "application/json; charset=utf-8").Code)
	other := call(`{"username":"other@example.com","password":"other account password"}`, "application/json; charset=utf-8")
	require.Equal(t, http.StatusOK, other.Code, other.Body.String())
	require.Equal(t, "no-store", other.Header().Get("Cache-Control"))
	require.Equal(t, http.StatusUnauthorized, call(invalid, "application/json").Code)
	require.Equal(t, http.StatusTooManyRequests, call(invalid, "application/json").Code, "other account's success cannot clear the first account's failures")

	form := call("username=other%40example.com&password=other+account+password", "application/x-www-form-urlencoded; charset=utf-8")
	require.Equal(t, http.StatusOK, form.Code, form.Body.String())

	refresh := httptest.NewRequest(http.MethodGet, "/api/v1/users/refresh", nil)
	refresh.Header.Set("Authorization", "bearer "+tokens.Raw)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, refresh)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}

func TestPasswordRecoveryCountsGenericSuccesses(t *testing.T) {
	app, router, _, _ := newFullPasskeyTestRouter(t, func(cfg *config.Config) {
		cfg.Auth.RateLimit.MaxAttempts = 2
		cfg.Auth.RateLimit.BaseBackoff = time.Minute
		cfg.Auth.RateLimit.MaxBackoff = time.Minute
	})
	require.NotNil(t, app)
	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/forgot-password", strings.NewReader(`{"email":"unknown@example.com"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if i < 2 {
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
		} else {
			require.Equal(t, http.StatusTooManyRequests, rec.Code)
			require.NotEmpty(t, rec.Header().Get("Retry-After"))
		}
	}
}
