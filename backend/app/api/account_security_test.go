package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestAccountLifecycleRequiresInteractiveSession(t *testing.T) {
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodDelete, "/api/v1/users/self", ""},
		{http.MethodPost, "/api/v1/users/logout/all", ""},
		{http.MethodPut, "/api/v1/users/self/change-password", `{"current":"correct horse battery staple","new":"valid new password"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			a, router, tokens, key := newFullPasskeyTestRouter(t, nil)
			call := func(bearer string) int {
				req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
				req.Header.Set("Authorization", "Bearer "+bearer)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec.Code
			}
			require.Equal(t, http.StatusForbidden, call(key))
			_, err := a.services.User.GetSelf(context.Background(), tokens.Raw)
			require.NoError(t, err, "the rejected API key must not revoke the interactive session")
			require.Equal(t, http.StatusNoContent, call(tokens.Raw))
		})
	}
}

func TestChangePasswordRejectsInvalidRequests(t *testing.T) {
	a, router, tokens, _ := newFullPasskeyTestRouter(t, nil)
	call := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/users/self/change-password", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens.Raw)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}

	for _, body := range []string{
		`{"current":"correct horse battery staple","new":"valid new password",`,
		`{"current":"correct horse battery staple","new":""}`,
		`{"current":"correct horse battery staple","new":"short"}`,
		`{"current":"incorrect password","new":"valid new password"}`,
	} {
		require.Equal(t, http.StatusBadRequest, call(body))
	}
	_, err := a.services.User.Login(context.Background(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err, "invalid requests must preserve the existing password")
	require.Equal(t, http.StatusNoContent, call(`{"current":"correct horse battery staple","new":"valid new password"}`))
	_, err = a.services.User.Login(context.Background(), mcpTestEmail, "valid new password", false)
	require.NoError(t, err)
}

func TestMCPAccountLifecycleRequiresInteractiveSession(t *testing.T) {
	o := newMCPOwner(t)
	key, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "account-lifecycle-test"})
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"users_self_delete", nil},
		{"users_change_password", map[string]any{"current": mcpTestPassword, "new": "valid new password"}},
	} {
		text, failed := o.callAs(key.Token, tc.name, tc.args)
		require.True(t, failed, "%s: %s", tc.name, text)
		require.Contains(t, text, "interactive session")
	}

	o.fails("users_change_password", map[string]any{"current": mcpTestPassword, "new": "short"}, "password must be at least")
	o.ok("users_change_password", map[string]any{"current": mcpTestPassword, "new": "valid new password"})
	o.ok("users_self_delete", nil)
}
