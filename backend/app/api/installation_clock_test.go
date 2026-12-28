package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestGarageNestedAssemblyClockRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	child := o.create("items_create", map[string]any{"name": "Nested child"})
	middle := o.create("items_create", map[string]any{"name": "Nested middle"})
	ancestor := o.create("items_create", map[string]any{"name": "Nested ancestor"})
	host := o.create("items_create", map[string]any{"name": "Nested host"})
	fit := func(key string, part, host uuid.UUID, clock string, order int) repo.InstallationCommandInput {
		return repo.InstallationCommandInput{RequestKey: key, Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: part, HostID: &host, At: garage.UsagePoint{Date: "2025-12-08", Time: clock, Order: order}}}}
	}
	post := func(path string, in repo.InstallationCommandInput) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(in)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/garage/installations"+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		return res
	}
	for _, in := range []repo.InstallationCommandInput{fit("clock-child", child, middle, "11:00", 1), fit("clock-middle", middle, ancestor, "", 2)} {
		res := post("", in)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	}
	bad := fit("clock-ancestor", ancestor, host, "10:00", 3)
	for _, path := range []string{"/preview", ""} {
		res := post(path, bad)
		require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), "local times disagree")
	}
	out, failed := o.callAs(o.token, changeInstallationsTool, map[string]any{"command": bad})
	require.True(t, failed, out)
	require.Contains(t, out, "local times disagree")
	bad.Changes[0].At.Time = "12:00"
	res := post("", bad)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var saved repo.InstallationActionView
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &saved))
	require.Len(t, saved.Changes, 1)
	require.Equal(t, bad.Changes[0].At, saved.Changes[0].Start)
}
