package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	changeInstallationsTool = "vehicles_change_installations"
	readInstallationsTool   = "vehicles_installation_history"
)

func TestGarageInstallationsRESTAndOAuth(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	host := o.create("items_create", map[string]any{"name": "Vehicle with accessories"})
	part := o.create("items_create", map[string]any{"name": "Accessory"})
	grant := func(scope string) string {
		browser := newMCPBrowser(t, o.r)
		return browser.tokens(browser.consent(o.token, scope)).AccessToken
	}
	reader, writer := grant(oauth.ScopeInventoryRead), grant(oauth.ScopeInventoryWrite)
	in := repo.InstallationCommandInput{RequestKey: "oauth-fit", Changes: []repo.InstallationChangeInput{{
		Kind: garage.FitPart, PartID: part, HostID: &host, At: garage.UsagePoint{Date: "2025-12-08", Order: 1},
	}}}
	args := map[string]any{"command": in}
	encoded, err := json.Marshal(args)
	require.NoError(t, err)
	mode := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", changeInstallationsTool, encoded)}
	_, denied := o.callRaw(reader, changeInstallationsTool, args)
	require.Contains(t, denied, "error")
	_, denied = o.callRaw(reader, garageCodeWrite, mode)
	require.Contains(t, denied, "error")
	logged, failed := o.callAs(writer, changeInstallationsTool, args)
	require.False(t, failed, logged)
	same, failed := o.callAs(writer, garageCodeWrite, mode)
	require.False(t, failed, same)
	var wrapped struct {
		Result json.RawMessage `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(same), &wrapped))
	require.JSONEq(t, logged, string(wrapped.Result))
	var result repo.InstallationActionView
	require.NoError(t, json.Unmarshal([]byte(logged), &result))
	require.Len(t, result.Changes, 1)
	read := func(gid uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/entities/"+host.String()+"/installations", nil)
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", gid.String())
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		return res
	}
	response := read(o.gid)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	listed, failed := o.callAs(reader, readInstallationsTool, map[string]any{"id": host})
	require.False(t, failed, listed)
	require.JSONEq(t, response.Body.String(), listed)
	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other fitment collection", o.uid)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, read(foreign.ID).Code)
}
