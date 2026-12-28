package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestNotifierUpdateAfterMembershipRevocationREST(t *testing.T) {
	o := newContactOwner(t, func(c *config.Config) { c.Notifier.AllowNets = []string{"127.0.0.1/8"} })
	ctx := context.Background()
	const email = "former-member@example.test"
	memberID, token := o.member(email)
	const body = `{"name":"Member fixture","isActive":true,"url":"generic+http://127.0.0.1:1/fixture"}`
	rec := garageRequest(o, token, http.MethodPost, "/notifiers", "application/json", strings.NewReader(body))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created repo.NotifierOut
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	path := "/notifiers/" + created.ID.String()
	rec = garageRequest(o, token, http.MethodPut, path, "application/json", strings.NewReader(body))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, err := o.a.repos.Groups.RemoveMember(ctx, o.gid, memberID, o.uid)
	require.NoError(t, err)
	// Removal creates a personal collection for an orphaned member. Login
	// again to prove the rejection is resource authorization, not a stale token.
	newToken, err := o.a.services.User.Login(ctx, email, "another long password", false)
	require.NoError(t, err)
	rec = garageRequest(o, newToken.Raw, http.MethodGet, "/notifiers", "application/json", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	const changed = `{"name":"Redirected","isActive":true,"url":"generic+http://127.0.0.1:1/changed"}`
	rec = garageRequest(o, newToken.Raw, http.MethodPut, path, "application/json", strings.NewReader(changed))
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	rec = garageRequest(o, newToken.Raw, http.MethodDelete, path, "application/json", nil)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	// The MCP endpoint must not allow a former member's old destination to
	// be deleted or updated from their replacement collection either.
	for _, tool := range []string{"notifiers_update", "notifiers_delete"} {
		_, isErr := o.callAs(newToken.Raw, tool, map[string]any{"id": created.ID})
		require.True(t, isErr, tool)
	}
}
