package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	providerListTool    = "vehicles_service_providers_list"
	providerGetTool     = "vehicles_service_provider_get"
	providerSaveTool    = "vehicles_service_provider_save"
	providerSetTool     = "vehicles_service_provider_set"
	providerIDKey       = "providerId"
	providerFixture     = "Synthetic Workshop"
	providerLocationKey = "location"
	providerReceiptKind = "receipt"
	providerActualCost  = "actual"
	providerNotesKey    = "notes"
)

func providerSaveArgs(id *uuid.UUID, revision int, key string, fields map[string]any) map[string]any {
	settings := map[string]any{testServiceRequestKey: key, testEnergyExpectedRevision: revision}
	for k, v := range fields {
		settings[k] = v
	}
	args := map[string]any{appointmentToolInput: settings}
	if id != nil {
		args[scheduleTestRecord] = *id
	}
	return args
}

func readProvider(o *mcpOwner, args map[string]any) repo.ServiceProvider {
	o.t.Helper()
	var result repo.ServiceProvider
	require.NoError(o.t, json.Unmarshal([]byte(o.ok(providerSaveTool, args)), &result))
	return result
}

func providerLinkArgs(item, record uuid.UUID, kind string, provider *uuid.UUID, revision int, key string) map[string]any {
	return map[string]any{"id": item, scheduleTestRecord: record, "kind": kind, appointmentToolInput: map[string]any{
		providerIDKey: provider, testEnergyExpectedRevision: revision, testServiceRequestKey: key,
	}}
}

func TestGarageServiceProviderDirectoryMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	args := providerSaveArgs(nil, 0, "ensure-workshop", map[string]any{"name": providerFixture, "contact": "fixture@example.test", providerLocationKey: "Fixture City"})
	saved := readProvider(o, args)
	require.NotEqual(t, uuid.Nil, saved.ID)
	require.Equal(t, saved, readProvider(o, args))
	reuse := providerSaveArgs(nil, 0, "ensure-coalesced", map[string]any{"name": " synthetic   WORKSHOP "})
	require.Equal(t, saved, readProvider(o, reuse))
	conflict := providerSaveArgs(nil, 0, "ensure-conflict", map[string]any{"name": providerFixture, providerLocationKey: "Other City"})
	o.fails(providerSaveTool, conflict, "provider name already exists")
	var page repo.ServiceProviderPage
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerListTool, map[string]any{testGarageSearchParam: "fixture city"})), &page))
	require.Equal(t, []repo.ServiceProvider{saved}, page.Providers)
	var restProviders []repo.ServiceProvider
	require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodGet, "/api/v1/garage/providers", nil, http.StatusOK), &restProviders))
	require.Equal(t, []repo.ServiceProvider{saved}, restProviders)
	var got repo.ServiceProvider
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerGetTool, map[string]any{"id": saved.ID})), &got))
	require.Equal(t, saved, got)
	edited := readProvider(o, providerSaveArgs(&saved.ID, saved.Revision, "edit-provider", map[string]any{providerNotesKey: "Confirmed provider"}))
	require.Equal(t, saved.Contact, edited.Contact)
	require.Equal(t, saved.Location, edited.Location)
	require.Equal(t, saved.Name, edited.Name)
	require.Equal(t, saved.Revision+1, edited.Revision)
	o.fails(providerSaveTool, providerSaveArgs(&saved.ID, saved.Revision, "stale-provider", map[string]any{providerLocationKey: "Stale"}), "service record changed")
	other := readProvider(o, providerSaveArgs(nil, 0, "other-provider", map[string]any{"name": "Another Workshop"}))
	o.fails(providerSaveTool, providerSaveArgs(&other.ID, other.Revision, "duplicate-rename", map[string]any{"name": providerFixture}), "already uses that name")
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerListTool, map[string]any{"limit": 1})), &page))
	require.Len(t, page.Providers, 1)
	require.NotNil(t, page.NextOffset)
	nextOffset := *page.NextOffset
	page = repo.ServiceProviderPage{}
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerListTool, map[string]any{"limit": 1, "offset": nextOffset})), &page))
	require.Len(t, page.Providers, 1)
	require.Nil(t, page.NextOffset)
	retired := readProvider(o, providerSaveArgs(&saved.ID, edited.Revision, "retire-provider", map[string]any{"retired": true}))
	require.True(t, retired.Retired)
	o.fails(providerSaveTool, providerSaveArgs(nil, 0, "ensure-retired", map[string]any{"name": providerFixture}), "provider name already exists")
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerListTool, map[string]any{testGarageSearchParam: providerFixture})), &page))
	require.Empty(t, page.Providers)
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerListTool, map[string]any{testGarageSearchParam: providerFixture, "includeRetired": true})), &page))
	require.Equal(t, []repo.ServiceProvider{retired}, page.Providers)

	b := newMCPBrowser(t, o.r)
	reader := b.tokens(b.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	_, denied := o.callRaw(reader, providerSaveTool, providerSaveArgs(nil, 0, "denied", map[string]any{"name": "Denied Workshop"}))
	require.Contains(t, denied, "error")
	raw, failed := o.callAs(reader, providerGetTool, map[string]any{"id": other.ID})
	require.False(t, failed, raw)
	require.Contains(t, raw, other.ID.String())
	b = newMCPBrowser(t, o.r)
	writer := b.tokens(b.consent(o.token, oauth.ScopeInventoryWrite)).AccessToken
	raw, failed = o.callAs(writer, providerSaveTool, providerSaveArgs(nil, 0, "writer-reuse", map[string]any{"name": other.Name}))
	require.False(t, failed, raw)
	require.Contains(t, raw, other.ID.String())

	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Foreign provider collection", o.uid)
	require.NoError(t, err)
	foreignID := uuid.New()
	require.NoError(t, o.a.db.GarageProvider.Create().SetID(foreignID).SetGroupID(foreign.ID).SetName("Foreign private shop").Exec(t.Context()))
	o.fails(providerGetTool, map[string]any{"id": foreignID}, "not found")
	o.fails(providerSaveTool, providerSaveArgs(&foreignID, 1, "foreign-edit", map[string]any{"name": "Denied"}), "not found")
	require.NotContains(t, o.ok(providerListTool, map[string]any{"includeRetired": true}), "Foreign private shop")
}

func TestGarageProviderOnlyServiceLinkMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Provider service fixture"})
	path := "/api/v1/entities/" + item.String()
	provider := readProvider(o, providerSaveArgs(nil, 0, "link-workshop", map[string]any{"name": providerFixture}))
	file, err := o.a.repos.Attachments.Create(t.Context(), item, repo.ItemCreateAttachment{
		Title: "Synthetic invoice.txt", Content: strings.NewReader("synthetic evidence"),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)
	evidence := []repo.EvidenceLink{{AttachmentID: file.ID, Kind: providerReceiptKind}}
	amount, total := int64(4500), int64(6000)
	lines := []repo.ServiceLineInput{{OperationKey: "engine_oil.replace", OperationRevision: 1, Notes: "preserve this note", ServiceBreakdown: garage.ServiceBreakdown{AmountMinor: &amount}}}
	cost := garage.ServiceCost{Payer: appointmentPayer, CostKind: providerActualCost, Currency: "usd", TotalMinor: &total}
	var visit repo.ServiceVisit
	require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodPost, path+"/visits", repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "visit-source"}, Title: "Documented service", Date: "2025-10-04", InvoiceNumber: "SYNTH-001",
		ServiceCost: cost, Lines: lines, Evidence: evidence,
	}, http.StatusCreated), &visit))
	var history repo.HistoricalService
	cost.Payer = "previous_owner"
	require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodPost, path+"/historical-services", repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "historical-source"}, Title: "Reported former-owner service",
		HistoricalDate: garage.HistoricalDate{Precision: "year", DateFrom: "2023-01-01", DateTo: "2023-12-31"}, Confidence: "reported", Provenance: "invoice",
		ServiceCost: cost, Lines: lines, Evidence: evidence, ReportedReading: "20500", ReadingUnit: "mi",
	}, http.StatusCreated), &history))
	link := providerLinkArgs(item, visit.ID, "visit", &provider.ID, visit.Revision, "link-visit")
	var linked repo.ServiceVisit
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerSetTool, link)), &linked))
	require.Equal(t, &provider.ID, linked.ProviderID)
	require.Equal(t, provider.Name, linked.ProviderName)
	require.Equal(t, visit.Revision+1, linked.Revision)
	expected := visit
	expected.ProviderID, expected.ProviderName, expected.Revision = linked.ProviderID, linked.ProviderName, linked.Revision
	require.Equal(t, expected, linked)
	require.JSONEq(t, o.ok(providerSetTool, link), o.ok(garageGetVisitTool, map[string]any{"id": item, scheduleTestRecord: visit.ID}))

	historyLink := providerLinkArgs(item, history.ID, "historical", &provider.ID, history.Revision, "link-history")
	var linkedHistory repo.HistoricalService
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerSetTool, historyLink)), &linkedHistory))
	require.Equal(t, &provider.ID, linkedHistory.ProviderID)
	require.Equal(t, provider.Name, linkedHistory.ProviderName)
	require.Equal(t, history.Revision+1, linkedHistory.Revision)
	expectedHistory := history
	expectedHistory.ProviderID, expectedHistory.ProviderName, expectedHistory.Revision = linkedHistory.ProviderID, linkedHistory.ProviderName, linkedHistory.Revision
	require.Equal(t, expectedHistory, linkedHistory)
	codeArgs, err := json.Marshal(historyLink)
	require.NoError(t, err)
	require.Contains(t, o.ok(garageCodeWrite, map[string]any{"code": fmt.Sprintf("return call('%s', %s);", providerSetTool, codeArgs)}), history.ID.String())
	o.fails(providerSetTool, providerLinkArgs(item, history.ID, "historical", nil, history.Revision, "stale-history"), "service record changed")
	cleared := providerLinkArgs(item, history.ID, "historical", nil, linkedHistory.Revision, "clear-history")
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerSetTool, cleared)), &history))
	require.Nil(t, history.ProviderID)
	require.Empty(t, history.ProviderName)
	q := map[string]any{"id": item, scheduleTestRecord: history.ID}
	require.JSONEq(t, o.ok(providerSetTool, cleared), o.ok("vehicles_historical_service_get", q))
	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Foreign provider", o.uid)
	require.NoError(t, err)
	foreignID := uuid.New()
	require.NoError(t, o.a.db.GarageProvider.Create().SetID(foreignID).SetGroupID(foreign.ID).SetName("Foreign").Exec(t.Context()))
	o.fails(providerSetTool, providerLinkArgs(item, visit.ID, "visit", &foreignID, linked.Revision, "foreign-link"), "not found")
	o.fails(providerSetTool, providerLinkArgs(uuid.New(), visit.ID, "visit", &provider.ID, linked.Revision, "foreign-item"), "not found")
	retired := readProvider(o, providerSaveArgs(&provider.ID, provider.Revision, "retire-link", map[string]any{"retired": true}))
	require.True(t, retired.Retired)
	o.fails(providerSetTool, providerLinkArgs(item, history.ID, "historical", &provider.ID, history.Revision, "retired-link"), "select an active provider")
	require.JSONEq(t, o.ok(garageGetVisitTool, map[string]any{"id": item, scheduleTestRecord: visit.ID}), o.ok(providerSetTool, link))
	reconciled := o.ok("vehicles_reconcile_service_history", map[string]any{
		"id": item, scheduleTestRecord: history.ID, "date": "2023-05-10",
		testServiceRequestKey: "provider-evidence-reconcile", testEnergyExpectedRevision: history.Revision,
	})
	var reconciledVisit repo.ServiceVisit
	require.NoError(t, json.Unmarshal([]byte(reconciled), &reconciledVisit))
	require.NotNil(t, reconciledVisit.Evidence)
	require.JSONEq(t, reconciled, o.ok(garageGetVisitTool, map[string]any{"id": item, scheduleTestRecord: reconciledVisit.ID}))
}

func TestGarageServiceProviderWorkloadDenied(t *testing.T) {
	workload := newWorkloadIdentityTest(t)
	a, router, token, _ := configureMCPTestRouter(t, workload.app, services.UserAuthTokenDetail{Raw: workload.session})
	identity := workload.exchangeToken(t)
	owner, err := a.services.User.GetSelf(t.Context(), token)
	require.NoError(t, err)
	o := &mcpOwner{t: t, a: a, r: router, token: token, uid: owner.ID, gid: owner.DefaultGroupID}
	enableTestGarage(t, o)
	saved := readProvider(o, providerSaveArgs(nil, 0, "private-provider", map[string]any{"name": providerFixture, "contact": "private@example.test"}))
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{providerListTool, nil},
		{providerGetTool, map[string]any{"id": saved.ID}},
		{providerSaveTool, providerSaveArgs(&saved.ID, saved.Revision, "denied-edit", map[string]any{providerNotesKey: "Denied edit"})},
		{providerSetTool, providerLinkArgs(uuid.New(), uuid.New(), "visit", &saved.ID, 1, "denied-link")},
	} {
		raw, denied := o.callAs(identity, tc.tool, tc.args)
		require.True(t, denied, "%s: %s", tc.tool, raw)
		require.NotContains(t, raw, "private@example.test")
	}
	var final repo.ServiceProvider
	require.NoError(t, json.Unmarshal([]byte(o.ok(providerGetTool, map[string]any{"id": saved.ID})), &final))
	require.Equal(t, saved, final)
}
