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
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const testUsageDimension = "dimension"

func TestUsageRESTAndMCPParity(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Classic fixture"})
	itemsPath := "/api/v1/entities/" + item.String()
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
	profile := do(http.MethodPut, itemsPath+"/vehicle", repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: "profile"}, o.gid)
	require.Equal(t, http.StatusOK, profile.Code, profile.Body.String())
	meterPath := itemsPath + "/meters"
	meterID := o.create("meters_save", map[string]any{
		"id": item, "settings": map[string]any{"name": "Odometer", testUsageDimension: "distance", "mode": "counter", "displayUnit": "mi", "primary": true, "requestKey": "odometer"},
	})
	meterPath += "/" + meterID.String()

	first := repo.ReadingUpdate{RequestKey: "first", UsageObservation: garage.UsageObservation{
		At: garage.UsagePoint{Date: "2025-04-01", Order: 1}, RawValue: "99980", Unit: "mi",
	}}
	record := do(http.MethodPost, meterPath+"/readings", first, o.gid)
	require.Equal(t, http.StatusCreated, record.Code, record.Body.String())
	args := map[string]any{
		"id": item, "reading": map[string]any{
			"at": map[string]any{"date": "2025-04-02", "order": 1}, "rawValue": "00025", "unit": "mi", "requestKey": "rollover",
			"transition": map[string]any{"kind": "rollover", "capacity": "100000", "unit": "mi"},
		},
	}
	rolled := o.ok("vehicles_record_odometer", args)
	var after repo.ReadingView
	require.NoError(t, json.Unmarshal([]byte(rolled), &after))
	require.Equal(t, "45", after.Known)
	require.Equal(t, "00025", after.RawValue)
	require.False(t, after.Lifetime)
	require.JSONEq(t, rolled, o.ok("vehicles_record_odometer", args))

	hist := do(http.MethodGet, meterPath, nil, o.gid)
	require.Equal(t, http.StatusOK, hist.Code)
	require.JSONEq(t, hist.Body.String(), o.ok("meters_history", map[string]any{"id": item, "meterId": meterID}))
	code := fmt.Sprintf("return call('meters_history', {id: '%s', meterId: '%s'});", item, meterID)
	require.Contains(t, o.ok("codemode_read", map[string]any{"code": code}), "00025")

	change := repo.ReadingUpdate{RequestKey: "correction", ExpectedRevision: 1, Reason: "Transcribed from inventory notes",
		UsageObservation: after.UsageObservation}
	change.RawValue = "00027"
	changePath := meterPath + "/readings/" + after.ID.String()
	check := do(http.MethodPost, changePath+"/preview", change, o.gid)
	require.Equal(t, http.StatusOK, check.Code, check.Body.String())
	require.Contains(t, check.Body.String(), `"known":"47"`)
	saved := do(http.MethodPut, changePath, change, o.gid)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	trail := do(http.MethodGet, changePath+"/corrections", nil, o.gid)
	require.Equal(t, http.StatusOK, trail.Code, trail.Body.String())
	require.JSONEq(t, trail.Body.String(), o.ok("meters_reading_corrections", map[string]any{
		"id": item, "meterId": meterID, "readingId": after.ID,
	}))
	checkUsageMCPScope(t, o, item, meterID, args)

	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other usage collection", o.uid)
	require.NoError(t, err)
	foreign := do(http.MethodGet, meterPath, nil, other.ID)
	require.Equal(t, http.StatusNotFound, foreign.Code)
	require.NotContains(t, foreign.Body.String(), "00027")
}

func checkUsageMCPScope(t *testing.T, o *mcpOwner, item, meterID uuid.UUID, args map[string]any) {
	t.Helper()
	browser := newMCPBrowser(t, o.r)
	token := browser.tokens(browser.consent(o.token))
	list := mcpPost(o.r, token.AccessToken, mcpListTools)
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), "meters_history")
	require.NotContains(t, list.Body.String(), "vehicles_record_odometer")
	_, failed := o.callAs(token.AccessToken, "meters_history", map[string]any{"id": item, "meterId": meterID})
	require.False(t, failed)
	_, refusal := o.callRaw(token.AccessToken, "vehicles_record_odometer", args)
	require.Contains(t, refusal, "error")
}
