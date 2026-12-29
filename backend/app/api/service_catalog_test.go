package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const catalogToolSettings = "settings"

const testGarageSearchParam = "search"

func TestCatalogLifetimePreviewRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	const manufacturerKey = "manufacturer"
	item := o.create("items_create", map[string]any{"name": "Lifetime bicycle", manufacturerKey: "Fixture", "modelNumber": "Road"})
	const ruleKey = "local.lifetime"
	useCatalog := func(revision int, unit string) *catalog.Catalog {
		t.Helper()
		bundle := catalog.Bundle{Schema: catalog.SchemaVersion, Version: unit, Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{{
			Key: ruleKey, Revision: revision, Operation: "drivetrain.inspect", OperationRevision: 1, Effect: "inspection_recorded", Mode: string(garage.ServiceRolling),
			Applies: catalog.Scope{Kind: "bicycle", Make: "Fixture", Model: "Road", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
			Limits:  []catalog.Limit{{Variant: "subsequent", Dimension: garage.Duration, Usage: []catalog.Value{{Amount: "100", Unit: unit}}}},
			Sources: []catalog.FactSource{{Publisher: "Fixture Shop", Document: "Local inspection", Edition: unit, URL: "https://example.test/manual", Locator: "Intervals"}},
		}}}
		data, err := json.Marshal(bundle)
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "local-catalog.json")
		require.NoError(t, os.WriteFile(path, data, 0o600))
		index, err := catalog.Load(path)
		require.NoError(t, err)
		o.a.services.Garage = services.New(o.a.repos, services.WithScheduleCatalog(index)).Garage
		o.r = chi.NewMux()
		o.a.mountRoutes(o.r, errchain.New(mid.Errors(zerolog.Nop())), o.a.repos)
		return index
	}
	call := func(method, endpoint string, body any) []byte {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/v1/entities/"+item.String()+endpoint, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", o.gid.String())
		rec := httptest.NewRecorder()
		o.r.ServeHTTP(rec, req)
		want := http.StatusOK
		if endpoint == "/meters" {
			want = http.StatusCreated
		}
		require.Equal(t, want, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}
	first := useCatalog(1, "min")
	call(http.MethodPut, "/vehicle", map[string]any{"kind": "bicycle", "modelYear": 2024, "market": "US", testServiceRequestKey: "lifetime-profile"})
	var meter repo.MeterSummary
	meterData := call(http.MethodPost, "/meters", repo.MeterUpdate{RequestKey: "lifetime-meter", MeterSettings: repo.MeterSettings{
		Name: "Lifetime", Dimension: garage.Duration, DisplayUnit: "min", Mode: garage.Counter, PriorKnown: true,
	}})
	require.NoError(t, json.Unmarshal(meterData, &meter))
	const variant = "subsequent"
	match := repo.CatalogMatchInput{Duty: catalog.Normal, Answers: map[string]string{}}
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: first.Digest(),
		NewPlanName: "Lifetime", RequestKey: "initial-lifetime",
		Selections: []repo.CatalogSelection{{Key: ruleKey, Baseline: garage.ServiceDateRange{Earliest: testDate, Latest: testDate},
			Limits: []repo.CatalogLimitChoice{{Variant: variant, MeterID: &meter.ID, BaselineLifetime: "1"}}}}}
	var initial repo.CatalogAdoptionPreview
	require.NoError(t, json.Unmarshal(call(http.MethodPost, "/catalog/preview", in), &initial))
	in.PreviewToken = initial.Token
	call(http.MethodPost, "/catalog/adopt", in)
	var current repo.ServiceScheduleSnapshot
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "/schedules", nil), &current))
	plan := current.Plans[0]
	rule := plan.Rules[0]
	second := useCatalog(2, "h")
	in = repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: second.Digest(),
		PlanID: &plan.ID, ExpectedPlanRevision: plan.Revision,
		Selections: []repo.CatalogSelection{{RuleID: &rule.ID, Key: ruleKey, ExpectedRevision: rule.Revision,
			Limits: []repo.CatalogLimitChoice{{Variant: variant, BaselineLifetime: "0.016667"}}}}}
	rest := call(http.MethodPost, "/catalog/preview", in)
	mcp := o.ok("vehicles_catalog_preview", map[string]any{"id": item.String(), catalogToolSettings: in})
	var preview, toolPreview repo.CatalogAdoptionPreview
	require.NoError(t, json.Unmarshal(rest, &preview))
	require.NoError(t, json.Unmarshal([]byte(mcp), &toolPreview))
	require.Equal(t, preview.Token, toolPreview.Token)
	require.Equal(t, preview.Changes[0].New.Limits, toolPreview.Changes[0].New.Limits)
	require.Equal(t, "0.016667", preview.Changes[0].New.Limits[0].BaselineTotal)
	require.NotContains(t, string(rest), "catalogBaseline")
	require.NotContains(t, string(rest), "1/60")
	require.NotContains(t, mcp, "1/60")
}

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
	for _, test := range []struct {
		query string
		make  string
		want  []string
	}{
		{"Aston Martin DB12", "Aston Martin", []string{"DB12 V8"}},
		{"Mercedes-Benz AMG C 43", "Mercedes-Benz", []string{"AMG C 43 4MATIC"}},
		{"VinFast VF 8", "VinFast", []string{"VF 8 Eco", "VF 8 Plus"}},
		{"VinFast VF 9", "VinFast", []string{"VF 9 Eco", "VF 9 Plus"}},
	} {
		const identityRoute = "/api/v1/garage/catalog/identities?"
		values := url.Values{"kind": {testGarageAutomobile}, testGarageSearchParam: {test.query}}
		response := do(http.MethodGet, identityRoute+values.Encode(), nil, o.gid)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		models := make([]string, 0, len(page.Identities))
		for _, row := range page.Identities {
			require.Equal(t, test.make, row.Make)
			require.Equal(t, "regulator", row.Basis)
			require.Equal(t, "US", row.Market)
			require.Equal(t, 2024, row.Year)
			models = append(models, row.Model)
		}
		require.ElementsMatch(t, test.want, models)
		if test.make == "Aston Martin" {
			payload := map[string]any{"kind": testGarageAutomobile, testGarageSearchParam: test.query}
			require.JSONEq(t, response.Body.String(), o.ok("vehicles_catalog_identities", payload))
		}
	}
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
