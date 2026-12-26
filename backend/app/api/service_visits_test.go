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

const serviceTestTitleKey = "title"

func TestGarageServiceRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Service target"})
	path := "/api/v1/entities/" + item.String()
	do := func(method, url string, body any, tenant uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, url, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		out := httptest.NewRecorder()
		o.r.ServeHTTP(out, req)
		return out
	}
	in := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "service-rest-mcp"},
		Title:          "First visit", Date: "2025-12-01", ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: "unknown"},
		Lines: []repo.ServiceLineInput{{OperationKey: "vehicle.inspect", OperationRevision: 1}},
	}
	preview := do(http.MethodPost, path+"/visits/preview", in, o.gid)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	require.Equal(t, "private, no-store", preview.Header().Get("Cache-Control"))
	saved := do(http.MethodPost, path+"/visits", in, o.gid)
	require.Equal(t, http.StatusCreated, saved.Code, saved.Body.String())
	var visit repo.ServiceVisit
	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &visit))
	args := map[string]any{"id": item.String(), "visit": map[string]any{
		serviceTestTitleKey: "First visit", "date": "2025-12-01", "payer": "current_owner", "costKind": "unknown", "requestKey": "service-rest-mcp",
		"lines": []map[string]any{{"operationKey": "vehicle.inspect", "operationRevision": 1}},
	}}
	require.Contains(t, o.ok("vehicles_log_service", args), visit.ID.String())
	history := do(http.MethodGet, path+"/service-history", nil, o.gid)
	require.Equal(t, http.StatusOK, history.Code, history.Body.String())
	require.JSONEq(t, history.Body.String(), o.ok("vehicles_service_history", map[string]any{"id": item.String()}))
	code := fmt.Sprintf("return call('vehicles_service_history', {id: '%s'});", item)
	require.Contains(t, o.ok("codemode_read", map[string]any{"code": code}), visit.ID.String())

	legacyURL := "/api/v1/maintenance/" + visit.EntryID.String()
	legacyDelete := do(http.MethodDelete, legacyURL, nil, o.gid)
	require.Equal(t, http.StatusConflict, legacyDelete.Code, legacyDelete.Body.String())
	legacyList := do(http.MethodGet, path+"/maintenance?status=completed&operation=vehicle.inspect", nil, o.gid)
	require.Equal(t, http.StatusOK, legacyList.Code, legacyList.Body.String())
	require.Equal(t, "private, no-store", legacyList.Header().Get("Cache-Control"))
	require.Contains(t, legacyList.Body.String(), visit.ID.String())

	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other service collection", o.uid)
	require.NoError(t, err)
	denied := do(http.MethodGet, path+"/visits/"+visit.ID.String(), nil, foreign.ID)
	require.Equal(t, http.StatusNotFound, denied.Code, denied.Body.String())

	deletePath := path + "/visits/" + visit.ID.String() + "?requestKey=delete-visit&expectedRevision=1"
	for range 2 {
		removed := do(http.MethodDelete, deletePath, nil, o.gid)
		require.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())
	}
}
