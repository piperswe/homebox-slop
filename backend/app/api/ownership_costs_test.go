package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const (
	ownershipMCPReport = "vehicles_ownership_costs"
	ownershipMCPBuyer  = "vehicles_export_service_history"
	ownershipAPICosts  = "/ownership-costs"
)

func TestGarageOwnershipRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Ownership API fixture"})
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
	costs := path + ownershipAPICosts
	zero := int64(0)
	posted := do(http.MethodPost, costs+"/expenses", repo.GarageExpenseInput{Kind: garage.ExpenseCharge, Category: garage.CostCharging,
		Title: "Confirmed free session", Date: "2025-06-01", AmountMinor: &zero, RequestKey: "free-session"}, o.gid)
	require.Equal(t, http.StatusCreated, posted.Code, posted.Body.String())
	require.Contains(t, posted.Body.String(), `"amountMinor":0`)
	report := do(http.MethodGet, costs+"?year=2025&category=charging", nil, o.gid)
	require.Equal(t, http.StatusOK, report.Code, report.Body.String())
	require.Equal(t, "private, no-store", report.Header().Get("Cache-Control"))
	require.Contains(t, report.Body.String(), `"amount":"0.00"`)
	readerBrowser := newMCPBrowser(t, o.r)
	readToken := readerBrowser.tokens(readerBrowser.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	args := map[string]any{"id": item.String(), "year": 2025, "category": "charging"}
	result, failed := o.callAs(readToken, ownershipMCPReport, args)
	require.False(t, failed, result)
	require.JSONEq(t, report.Body.String(), result)
	code := fmt.Sprintf("return call('%s', {id: '%s', year: 2025, category: 'charging'});", ownershipMCPReport, item)
	result, failed = o.callAs(readToken, "codemode_read", map[string]any{"code": code})
	require.False(t, failed, result)
	require.Contains(t, result, "Confirmed free session")
	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other ownership collection", o.uid)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, do(http.MethodGet, costs, nil, other.ID).Code)
	csv := do(http.MethodGet, costs+"/csv", nil, o.gid)
	require.Equal(t, http.StatusOK, csv.Code, csv.Body.String())
	require.Contains(t, csv.Header().Get("Content-Disposition"), "ownership-costs.csv")
	require.Contains(t, csv.Body.String(), "Confirmed free session")
}

func TestGarageBuyerRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Identity owner@example.test"})
	path := "/api/v1/entities/" + item.String()
	zero := int64(0)
	body, err := json.Marshal(repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "buyer-api-visit"},
		Title:          "Private title (555) 555-5555", Date: "2025-06-02", Notes: "seller@example.test",
		ServiceCost: garage.ServiceCost{Payer: appointmentPayer, CostKind: "no_charge", Currency: "usd", TotalMinor: &zero},
	})
	require.NoError(t, err)
	logVisit := httptest.NewRequest(http.MethodPost, path+"/visits", bytes.NewReader(body))
	logVisit.Header.Set("Content-Type", "application/json")
	logVisit.Header.Set("Authorization", "Bearer "+o.token)
	visit := httptest.NewRecorder()
	o.r.ServeHTTP(visit, logVisit)
	require.Equal(t, http.StatusCreated, visit.Code, visit.Body.String())
	require.Contains(t, visit.Body.String(), "seller@example.test")
	reader := newMCPBrowser(t, o.r)
	token := reader.tokens(reader.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	text, failed := o.callAs(token, ownershipMCPBuyer, map[string]any{"id": item.String()})
	require.False(t, failed, text)
	var preview garage.BuyerHistory
	require.NoError(t, json.Unmarshal([]byte(text), &preview))
	require.Len(t, preview.Entries, 1)
	require.Empty(t, preview.Entries[0].Title)
	require.Empty(t, preview.Entries[0].Notes)
	download, failed := o.callAs(token, ownershipMCPBuyer, map[string]any{"id": item.String(), "previewToken": preview.PreviewToken})
	require.False(t, failed, download)
	require.Contains(t, download, "service-history.html")
	require.NotContains(t, download, "5555")

	payload, err := json.Marshal(services.GarageBuyerDownload{PreviewToken: preview.PreviewToken})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path+"/buyer-history/download", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.token)
	out := httptest.NewRecorder()
	o.r.ServeHTTP(out, req)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	require.Equal(t, "private, no-store", out.Header().Get("Cache-Control"))
	require.Contains(t, out.Header().Get("Content-Disposition"), "service-history.html")
	require.NotContains(t, out.Body.String(), "seller@example.test")
}

func TestGarageBuyerIdentifierAuthorization(t *testing.T) {
	workload := newWorkloadIdentityTest(t)
	workloadToken := workload.exchangeToken(t)
	workload.app.conf.Web.AppBase = "/"
	workload.app.bus = eventbus.New()
	router := chi.NewMux()
	workload.app.mountRoutes(router, errchain.New(mid.Errors(zerolog.Nop())), workload.app.repos)

	owner, err := workload.app.services.User.GetSelf(t.Context(), workload.session)
	require.NoError(t, err)
	enableTestGarage(t, &mcpOwner{a: workload.app, gid: owner.DefaultGroupID})
	item, err := workload.app.repos.Entities.Create(t.Context(), owner.DefaultGroupID, repo.EntityCreate{
		Name: "Buyer identifier fixture", Quantity: 1,
	})
	require.NoError(t, err)

	path := "/api/v1/entities/" + item.ID.String()
	do := func(method, suffix, token string, input any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(input)
		require.NoError(t, err)
		request := httptest.NewRequest(method, path+suffix, bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
		return response
	}
	const vin = "1M8GDM9AXKP042788"
	setup := do(http.MethodPut, "/vehicle", workload.session, repo.VehicleUpdate{
		Kind: testGarageAutomobile, VIN: vin, RequestKey: "buyer-identifier-access",
	})
	require.Equal(t, http.StatusOK, setup.Code, setup.Body.String())

	preview := func(token string, selection garage.BuyerHistorySelection) garage.BuyerHistory {
		t.Helper()
		response := do(http.MethodPost, "/buyer-history/preview", token, selection)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var result garage.BuyerHistory
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.NotEmpty(t, result.PreviewToken)
		return result
	}
	const downloadPath = "/buyer-history/download"
	for _, token := range []string{workload.session, workloadToken} {
		redacted := preview(token, garage.BuyerHistorySelection{})
		require.Empty(t, redacted.Vehicle.VIN)
		response := do(http.MethodPost, downloadPath, token, services.GarageBuyerDownload{PreviewToken: redacted.PreviewToken})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.NotContains(t, response.Body.String(), vin)
	}

	selected := garage.BuyerHistorySelection{Identifiers: true}
	authorized := preview(workload.session, selected)
	require.Equal(t, vin, authorized.Vehicle.VIN)
	download := services.GarageBuyerDownload{BuyerHistorySelection: selected, PreviewToken: authorized.PreviewToken}
	response := do(http.MethodPost, downloadPath, workload.session, download)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), vin)

	deniedPreview := do(http.MethodPost, "/buyer-history/preview", workloadToken, selected)
	deniedDownload := do(http.MethodPost, downloadPath, workloadToken, download)
	for _, denied := range []*httptest.ResponseRecorder{deniedPreview, deniedDownload} {
		require.Equal(t, http.StatusForbidden, denied.Code, denied.Body.String())
		require.Contains(t, denied.Body.String(), services.ErrVehicleIdentifiers.Error())
		require.NotContains(t, denied.Body.String(), vin)
	}
}

func TestGarageDispositionRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Disposition API fixture"})
	path := "/api/v1/entities/" + item.String()
	const tool = "vehicles_disposition_save"
	do := func(method, suffix string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path+suffix, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", o.gid.String())
		out := httptest.NewRecorder()
		o.r.ServeHTTP(out, req)
		return out
	}
	getReport := func(suffix string) repo.OwnershipReport {
		t.Helper()
		out := do(http.MethodGet, ownershipAPICosts+suffix, nil)
		require.Equal(t, http.StatusOK, out.Code, out.Body.String())
		var report repo.OwnershipReport
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &report))
		return report
	}
	setup := do(http.MethodPut, "/vehicle", repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: "setup-disposition"})
	require.Equal(t, http.StatusOK, setup.Code, setup.Body.String())
	report := getReport("")
	args := map[string]any{"id": item.String(), appointmentToolInput: map[string]any{
		"kind": "other", "precision": "month", "date": "2024-02", "amountMinor": 1250,
		"notes": "Source says February", "reviewDisposition": true, testServiceRequestKey: "mcp-disposition",
		"expectedUpdatedAt": report.ItemUpdatedAt.Format(time.RFC3339Nano),
	}}

	browser := newMCPBrowser(t, o.r)
	reader := browser.tokens(browser.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	denied := mcpPost(o.r, reader, map[string]any{
		keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	require.Contains(t, denied.Body.String(), `"error"`)
	require.Nil(t, getReport("").Disposition)
	result, failed := o.callAs(o.token, tool, args)
	require.False(t, failed, result)
	report = getReport("?from=2024-02-01&to=2024-02-29")
	require.Equal(t, "2024-02", report.Disposition.Date)
	require.Equal(t, "12.50", report.DispositionProceeds.Amounts[0].Amount)
	report = getReport("?from=2024-02-01&to=2024-02-28")
	require.Equal(t, 1, report.DispositionProceeds.ExcludedByDate)
	require.Empty(t, report.DispositionProceeds.Amounts)

	zero := int64(0)
	correction := repo.DispositionInput{DispositionFields: garage.DispositionFields{
		Kind: garage.DispositionGift, Precision: garage.DispositionUndated, Notes: "Gift, date unspecified"},
		AmountMinor: &zero, ExpectedUpdatedAt: *report.ItemUpdatedAt, ReviewDisposition: true, RequestKey: "rest-correction"}
	out := do(http.MethodPut, ownershipAPICosts+"/disposition", correction)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	require.Contains(t, out.Body.String(), `"amountMinor":0`)
	// Item edits cannot change the price confirmation of a Garage disposition.
	priceEdit := map[string]any{"id": item, testSoldPriceKnown: false}
	o.fails("items_update", priceEdit, "use the Garage disposition editor")
	for _, dryRun := range []bool{true, false} {
		row := callPriceBatch(t, o, "items_batch_update", "updates", priceEdit, dryRun)
		require.Equal(t, "error", row.Status)
		require.Contains(t, row.Error, "use the Garage disposition editor")
	}
	require.True(t, o.entity(item).SoldPriceKnown)

	out = do(http.MethodGet, ownershipAPICosts+"/sale-checklist", nil)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	var checklist repo.GarageSaleChecklist
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &checklist))
	require.True(t, checklist.Disposed)
	require.False(t, checklist.Sold)
	report = getReport("")
	out = do(http.MethodPut, ownershipAPICosts+"/sale", repo.OwnershipTransactionInput{
		Date: "2024-02-29", ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "legacy-conflict", ReviewSale: true})
	require.Equal(t, http.StatusConflict, out.Code, out.Body.String())

	query := url.Values{"expectedUpdatedAt": {report.ItemUpdatedAt.Format(time.RFC3339Nano)},
		testServiceRequestKey: {"clear-disposition"}, "confirmGarageResume": {"true"}}
	out = do(http.MethodDelete, ownershipAPICosts+"/disposition?"+query.Encode(), nil)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	require.Nil(t, getReport("").Disposition)
}
