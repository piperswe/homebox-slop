package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestProfileOIDCConfirmationAndAccountDeletion(t *testing.T) {
	const appBase = "/inventory"
	o := newContactOwner(t, func(c *config.Config) {
		c.Web.AppBase = appBase
	})
	linked, err := o.a.repos.Users.SetOIDCIdentityIfUnset(t.Context(), o.uid, "https://issuer.example", "profile-fixture")
	require.NoError(t, err)
	require.True(t, linked)

	const self = appBase + "/api/v1/users/self"
	send := func(method, path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		o.r.ServeHTTP(rec, req)
		return rec
	}

	unlink := self + "/oidc/unlink"
	wrong := send(http.MethodPost, unlink, o.token, `{"password":"fixture mismatch"}`)
	require.Equal(t, http.StatusUnprocessableEntity, wrong.Code, wrong.Body.String())
	require.JSONEq(t, `{"error":"oidc_password_mismatch"}`, wrong.Body.String())
	require.Equal(t, http.StatusOK, send(http.MethodGet, self, o.token, "").Code)
	require.Equal(t, http.StatusUnauthorized, send(http.MethodPost, unlink, "", `{"password":"fixture mismatch"}`).Code)

	unlinked := send(http.MethodPost, unlink, o.token, `{"password":"correct horse battery staple"}`)
	require.Equal(t, http.StatusNoContent, unlinked.Code, unlinked.Body.String())
	account, err := o.a.repos.Users.GetOneID(t.Context(), o.uid)
	require.NoError(t, err)
	require.Nil(t, account.OidcSubject)

	deleted := send(http.MethodDelete, self, o.token, "")
	require.Equal(t, http.StatusNoContent, deleted.Code, deleted.Body.String())
	cookies := deleted.Result().Cookies()
	require.NotEmpty(t, cookies)
	var tokenExpired bool
	for _, cookie := range cookies {
		require.Equal(t, appBase, cookie.Path)
		require.True(t, cookie.Expires.Before(time.Now()))
		if cookie.Name == testSessionCookie {
			tokenExpired = true
			require.Empty(t, cookie.Value)
			require.True(t, cookie.HttpOnly)
		}
	}
	require.True(t, tokenExpired)
	require.Equal(t, http.StatusUnauthorized, send(http.MethodGet, self, o.token, "").Code)
}
