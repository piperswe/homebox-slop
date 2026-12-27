package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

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
