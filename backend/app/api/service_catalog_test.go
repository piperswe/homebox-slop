package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const catalogToolSettings = "settings"

func TestCatalogRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Catalog bicycle", "manufacturer": "Velotric", "modelNumber": "Fold 1"})
	root := "/api/v1/entities/" + item.String()
	do := func(method, path string, body any, tenant uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		response := httptest.NewRecorder()
		o.r.ServeHTTP(response, req)
		return response
	}
	profileInput := map[string]any{"kind": "bicycle", "modelYear": 2024, "market": "US", "trim": "Original trim", testServiceRequestKey: "bike-profile", "capabilities": map[string]any{
		"identifierFormat": "frame", "wheelLayout": "inline", "propulsion": "electric_assist", "finalDrive": "chain", "suspension": "none", "battery": "none", "distanceUnit": "none", "ridingHours": true,
	}}
	profile := do(http.MethodPut, root+"/vehicle", profileInput, o.gid)
	require.Equal(t, http.StatusOK, profile.Code, profile.Body.String())
	match := map[string]any{"duty": "normal"}
	response := do(http.MethodPost, root+"/catalog/matches", match, o.gid)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	var matched repo.CatalogMatchResult
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &matched))
	require.Len(t, matched.Matches, 1)
	require.JSONEq(t, response.Body.String(), o.ok("vehicles_catalog_match", map[string]any{"id": item.String(), catalogToolSettings: match}))
	identity := do(http.MethodGet, "/api/v1/garage/catalog/identities?kind=bicycle&search=Velotric&limit=1", nil, o.gid)
	require.Equal(t, http.StatusOK, identity.Code, identity.Body.String())
	var page catalog.IdentityPage
	require.NoError(t, json.Unmarshal(identity.Body.Bytes(), &page))
	require.Len(t, page.Identities, 1)
	require.Equal(t, 1, page.NextOffset)
	readerBrowser := newMCPBrowser(t, o.r)
	reader := readerBrowser.tokens(readerBrowser.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	settings := map[string]any{"catalogHash": matched.CatalogHash, "duty": "normal", "expectedPlanRevision": 0, "newPlanName": "Manufacturer bike",
		"selections": []any{map[string]any{"key": matched.Matches[0].Rule.Key, "expectedRevision": 0, "baseline": map[string]any{"earliest": "2026-01-01", "latest": "2026-01-01"}, "limits": []any{map[string]any{"variant": "subsequent", "override": map[string]any{"months": 8, "days": 0}}}}}}
	payload := map[string]any{"id": item.String(), catalogToolSettings: settings}
	preview, failed := o.callAs(reader, "vehicles_catalog_preview", payload)
	require.False(t, failed, preview)
	var plan repo.CatalogAdoptionPreview
	require.NoError(t, json.Unmarshal([]byte(preview), &plan))
	require.Equal(t, 8, plan.Changes[0].New.Limits[0].Months)
	require.Equal(t, 6, plan.Changes[0].New.Limits[0].SourceMonths)
	settings["previewToken"], settings[testServiceRequestKey] = plan.Token, "catalog-apply-api"
	_, denied := o.callRaw(reader, "vehicles_catalog_adopt", payload)
	require.Contains(t, denied, "error")
	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other catalog collection", o.uid)
	require.NoError(t, err)
	wrong := do(http.MethodPost, root+"/catalog/matches", match, other.ID)
	require.Equal(t, http.StatusNotFound, wrong.Code, wrong.Body.String())
	applied := do(http.MethodPost, root+"/catalog/adopt", settings, o.gid)
	require.Equal(t, http.StatusOK, applied.Code, applied.Body.String())

	var vehicle repo.VehicleDetail
	require.NoError(t, json.Unmarshal(profile.Body.Bytes(), &vehicle))
	profileInput["trim"], profileInput["expectedRevision"], profileInput[testServiceRequestKey] = "Corrected trim", vehicle.Profile.Revision, "correct-bike-profile"
	corrected := do(http.MethodPut, root+"/vehicle", profileInput, o.gid)
	require.Equal(t, http.StatusOK, corrected.Code, corrected.Body.String())
	current := do(http.MethodGet, root+"/schedules", nil, o.gid)
	require.Equal(t, http.StatusOK, current.Code, current.Body.String())
	var paused repo.ServiceScheduleSnapshot
	require.NoError(t, json.Unmarshal(current.Body.Bytes(), &paused))
	require.Len(t, paused.Statuses, 1)
	require.True(t, paused.Statuses[0].ApplicabilityReview)
	decision := map[string]any{"occurrence": paused.Statuses[0].Occurrence, "kind": "skip", "reason": "Owner decision", testServiceRequestKey: "skip-review-rest"}
	rejected := do(http.MethodPost, root+"/schedules/decisions", decision, o.gid)
	require.Equal(t, http.StatusBadRequest, rejected.Code, rejected.Body.String())
	require.Contains(t, rejected.Body.String(), "confirm catalog applicability")
	decision[testServiceRequestKey] = "skip-review-mcp"
	out, failed := o.callAs(o.token, "vehicles_service_decision_apply", map[string]any{"id": item.String(), catalogToolSettings: decision})
	require.True(t, failed, out)
}
