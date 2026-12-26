package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	testEnergyQuantity         = "quantity"
	testEnergyExpectedRevision = "expectedRevision"
)

func TestGarageEnergyRESTAndMCPPrivacy(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Plug-in hybrid fixture"})
	base := "/api/v1/entities/" + item.String()
	do := func(method, path string, body any, tenant uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		out := httptest.NewRecorder()
		o.r.ServeHTTP(out, req)
		require.Equal(t, "private, no-store", out.Header().Get("Cache-Control"))
		return out
	}
	out := do(http.MethodPut, base+"/vehicle", repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: "profile"}, o.gid)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	const station = "A station entered only by the owner"
	payload := map[string]any{
		"stream": "charging", "energyType": "electricity", "basis": "wall", "unit": "kWh", testEnergyQuantity: "21.25",
		"at": "2024-02-29T20:10:00Z", "full": true, "station": station, testServiceRequestKey: "charge-1",
	}
	created := do(http.MethodPost, base+"/energy", payload, o.gid)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var event repo.EnergyEventView
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &event))
	require.Nil(t, event.Expense.Amount)

	defaults := do(http.MethodGet, base+"/energy", nil, o.gid)
	require.Equal(t, http.StatusOK, defaults.Code, defaults.Body.String())
	require.NotContains(t, defaults.Body.String(), station)
	require.Contains(t, defaults.Body.String(), "21.25")
	require.NotContains(t, defaults.Body.String(), "mpgUs")
	private := do(http.MethodGet, base+"/energy?includeStations=true", nil, o.gid)
	require.Contains(t, private.Body.String(), station)
	eventPath := base + "/energy/" + event.ID.String()
	redactedEvent := do(http.MethodGet, eventPath, nil, o.gid)
	require.Equal(t, http.StatusOK, redactedEvent.Code, redactedEvent.Body.String())
	require.NotContains(t, redactedEvent.Body.String(), station)
	privateEvent := do(http.MethodGet, eventPath+"?includeStations=true", nil, o.gid)
	require.Equal(t, http.StatusOK, privateEvent.Code, privateEvent.Body.String())
	require.Contains(t, privateEvent.Body.String(), station)
	args := map[string]any{"id": item}
	require.JSONEq(t, defaults.Body.String(), o.ok("vehicles_energy_history", args))
	code := fmt.Sprintf("return call('vehicles_energy_history', {id: '%s'});", item)
	nested := o.ok("codemode_read", map[string]any{"code": code})
	require.Contains(t, nested, "21.25")
	require.NotContains(t, nested, station)

	browser := newMCPBrowser(t, o.r)
	token := browser.tokens(browser.consent(o.token))
	list := mcpPost(o.r, token.AccessToken, mcpListTools)
	require.Contains(t, list.Body.String(), "vehicles_energy_history")
	require.NotContains(t, list.Body.String(), "vehicles_energy_save")
	require.NotContains(t, list.Body.String(), "vehicles_energy_delete")
	_, failed := o.callAs(token.AccessToken, "vehicles_energy_history", args)
	require.False(t, failed)
	_, refusal := o.callRaw(token.AccessToken, "vehicles_energy_delete", map[string]any{
		"id": item, "eventId": event.ID, testEnergyExpectedRevision: event.Revision, testServiceRequestKey: "refused",
	})
	require.Contains(t, refusal, "error")

	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other energy collection", o.uid)
	require.NoError(t, err)
	foreign := do(http.MethodGet, base+"/energy?includeStations=true", nil, other.ID)
	require.Equal(t, http.StatusNotFound, foreign.Code)
	require.NotContains(t, foreign.Body.String(), station)
	foreignEvent := do(http.MethodGet, eventPath+"?includeStations=true", nil, other.ID)
	require.Equal(t, http.StatusNotFound, foreignEvent.Code)
	require.NotContains(t, foreignEvent.Body.String(), station)

	removePath := fmt.Sprintf("%s/energy/%s?expectedRevision=1&requestKey=remove", base, event.ID)
	removed := do(http.MethodDelete, removePath, nil, o.gid)
	require.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())
	expense, err := o.a.services.Garage.GarageExpense(services.Context{Context: t.Context(), GID: o.gid, UID: o.uid}, item, event.Expense.ID)
	require.NoError(t, err)
	require.NotContains(t, expense.Title, station)
}
