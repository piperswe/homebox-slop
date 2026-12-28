package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestGarageOwnershipRESTAndMCPRedaction(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Ownership parity fixture"})
	path := "/api/v1/entities/" + item.String() + "/garage-ownership"
	do := func(method, path string, tenant uuid.UUID, body any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		w := httptest.NewRecorder()
		o.r.ServeHTTP(w, req)
		return w
	}
	const privateTitle = "Contract redaction fixture"
	const contact = "PRIVATE claim email"
	const plate = "PRIVATE-PLATE"
	warranty := do(http.MethodPost, path+"/warranties", o.gid, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "coverage"}, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "factory", Name: privateTitle, ClaimContact: contact, WarrantyTerms: garage.WarrantyTerms{Lifetime: true},
		},
	})
	require.Equal(t, http.StatusCreated, warranty.Code, warranty.Body.String())
	renewal := do(http.MethodPost, path+"/renewals", o.gid, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "renewal"}, GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "registration", Jurisdiction: "TX", EffectiveOn: "2026-01-01", ExpiresOn: "2090-01-01", Reference: "PRIVATE reference",
		},
		Plate: &repo.GaragePlateFields{Jurisdiction: "TX", Plate: plate, EffectiveOn: "2026-01-01"},
	})
	require.Equal(t, http.StatusCreated, renewal.Code, renewal.Body.String())
	rest := do(http.MethodGet, path, o.gid, nil)
	require.Equal(t, http.StatusOK, rest.Code, rest.Body.String())
	require.Equal(t, "private, no-store", rest.Header().Get("Cache-Control"))
	require.Contains(t, rest.Body.String(), plate)
	require.Contains(t, rest.Body.String(), contact)

	const tool = "vehicles_coverage_lookup"
	direct := o.ok(tool, map[string]any{"id": item})
	mode := o.ok("codemode_read", map[string]any{"code": `return call("vehicles_coverage_lookup", {id: "` + item.String() + `"});`})
	for _, result := range []string{direct, mode} {
		require.Contains(t, result, "lifetime")
		require.Contains(t, result, "2090-01-01")
		require.NotContains(t, result, privateTitle)
		require.NotContains(t, result, "PRIVATE")
	}
	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other ownership collection", o.uid)
	require.NoError(t, err)
	missing := do(http.MethodGet, path, other.ID, nil)
	require.Equal(t, http.StatusNotFound, missing.Code, missing.Body.String())
	o.fails(tool, map[string]any{"id": uuid.New()}, "not_found")
}

func TestGarageAdoptRecordedWheelWarranty(t *testing.T) {
	owner := newContactOwner(t)
	enableTestGarage(t, owner)
	item := owner.create("items_create", map[string]any{"name": "Recorded tire warranty"})
	other := owner.create("items_create", map[string]any{"name": "Different tire"})
	wheel, err := owner.a.db.GarageWheelItem.Create().SetItemID(item).SetKind(garage.TireKind).
		SetWarrantyDistance("40000").SetWarrantyUnit("mi").SetWarrantyMonths(36).SetWarrantyNotes("PRIVATE older receipt").Save(t.Context())
	require.NoError(t, err)
	path := func(id uuid.UUID) string {
		return "/api/v1/entities/" + id.String() + "/garage-ownership/warranties/adopt-wheel"
	}
	send := func(id uuid.UUID, body repo.GarageWheelWarrantyAdoption) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path(id), bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+owner.token)
		req.Header.Set("X-Tenant", owner.gid.String())
		response := httptest.NewRecorder()
		owner.r.ServeHTTP(response, req)
		return response
	}
	redacted := owner.ok("vehicles_wheel_item", map[string]any{"id": item})
	require.NotContains(t, redacted, "40000")
	require.NotContains(t, redacted, "PRIVATE")
	command := repo.GarageWheelWarrantyAdoption{SourceID: wheel.ID,
		ServiceCommand: repo.ServiceCommand{ExpectedRevision: wheel.Revision, RequestKey: "adopt-wheel"},
		GarageCoverageFields: repo.GarageCoverageFields{Kind: "tire", Name: "Previous tire warranty", Notes: wheel.WarrantyNotes,
			WarrantyTerms: garage.WarrantyTerms{DurationMonths: 36, UsageLimit: "40000", UsageUnit: "mi", UsageMode: garage.UsageRelative, UsageSource: garage.UsageMounted}}}
	foreign := send(other, command)
	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())
	saved := send(item, command)
	require.Equal(t, http.StatusCreated, saved.Code, saved.Body.String())
	require.Equal(t, "private, no-store", saved.Header().Get("Cache-Control"))
	const lookup = "vehicles_coverage_lookup"
	coverage := owner.ok(lookup, map[string]any{"id": item})
	require.Contains(t, coverage, "40000")
	require.Contains(t, coverage, "uncertain")
	require.NotContains(t, coverage, "PRIVATE")
	require.NotContains(t, coverage, wheel.ID.String())
}

const testGarageImportPayer = "payer"

func TestGarageDocumentImportMCP(t *testing.T) {
	o := newContactOwner(t)
	item := o.create("items_create", map[string]any{"name": "Imported vehicle"})
	checkGarageImportVehicleErrors(t, o, item)

	var upload struct {
		Attachment struct {
			ID uuid.UUID `json:"id"`
		} `json:"attachment"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_upload", map[string]any{
		"itemId": item, "filename": "service.pdf", "type": "receipt",
		"contentBase64": base64.StdEncoding.EncodeToString(makeTestPDF("garage-import")),
	})), &upload))
	require.NotEqual(t, uuid.Nil, upload.Attachment.ID)
	settings := map[string]any{
		"attachmentId": upload.Attachment.ID, "category": "invoice", serviceTestTitleKey: "Service packet",
		testServiceRequestKey: "document-create", testEnergyExpectedRevision: 0,
	}
	args := map[string]any{"id": item, appointmentToolInput: settings}
	id := o.create("vehicles_document_save", args)
	require.Equal(t, id, o.create("vehicles_document_save", args))
	var page repo.GarageDocumentPage
	read := map[string]any{"id": item, "category": "invoice", "limit": 1}
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_documents_list", read)), &page))
	require.Len(t, page.Documents, 1)
	require.Equal(t, id, page.Documents[0].ID)
	require.Equal(t, upload.Attachment.ID, page.Documents[0].AttachmentID)
	settings[serviceTestTitleKey] = "Changed payload on original key"
	o.fails("vehicles_document_save", args, `"code":"conflict"`)
	settings[serviceTestTitleKey] = "Corrected service packet"
	settings[testServiceRequestKey] = "document-edit"
	settings[testEnergyExpectedRevision] = page.Documents[0].Revision
	args[scheduleTestRecord] = id
	require.Equal(t, id, o.create("vehicles_document_save", args))
	settings[testServiceRequestKey] = "stale-edit"
	_, failed := o.callAs(o.token, "vehicles_document_save", args)
	require.True(t, failed)
	require.Contains(t, o.ok("vehicles_documents_list", read), "Corrected service packet")

	o.ok("vehicles_historical_service_save", map[string]any{"id": item, appointmentToolInput: map[string]any{
		testServiceRequestKey: "history-1", testEnergyExpectedRevision: 0, serviceTestTitleKey: "Previous owner's service",
		"precision": serviceTestUnknownCost, "provenance": "invoice", "confidence": "verified",
		testGarageImportPayer: "previous_owner", "costKind": serviceTestUnknownCost,
	}})
	require.Contains(t, o.ok("vehicles_service_history", map[string]any{"id": item}), "Previous owner's service")
	o.ok("vehicles_renewal_save", map[string]any{"id": item, appointmentToolInput: map[string]any{
		testServiceRequestKey: "registration-1", testEnergyExpectedRevision: 0, "kind": "registration",
		"jurisdiction": "TX", "effectiveOn": testDate,
	}})
	require.Contains(t, o.ok("vehicles_ownership_get", map[string]any{"id": item}), testDate)
	checkGarageDocumentLinkRevision(t, o, item, id, read)
	_, failed = o.callAs(o.token, "vehicles_documents_list", map[string]any{"id": uuid.New()})
	require.True(t, failed)
}

func checkGarageDocumentLinkRevision(t *testing.T, o *mcpOwner, item, document uuid.UUID, read map[string]any) {
	t.Helper()
	claim := o.create("vehicles_provenance_save", map[string]any{"id": item, appointmentToolInput: map[string]any{
		testServiceRequestKey: "document-provenance-fixture", testEnergyExpectedRevision: 0,
		"kind": "previous_owner", "subject": "Claimed prior keeper", "source": "Archival notes",
		"confidence": "reported", "precision": serviceTestUnknownCost, "originality": serviceTestUnknownCost,
	}})
	target := map[string]any{"kind": "provenance", "id": claim, testEnergyExpectedRevision: 0}
	settings := map[string]any{testServiceRequestKey: "document-stale-link", "target": target}
	args := map[string]any{"id": item, scheduleTestRecord: document, appointmentToolInput: settings}
	o.fails("vehicles_document_link", args, "conflict")
	var page repo.GarageDocumentPage
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_documents_list", read)), &page))
	require.Empty(t, page.Documents[0].Links)
	settings[testServiceRequestKey] = "document-current-link"
	target[testEnergyExpectedRevision] = 1
	link := o.create("vehicles_document_link", args)
	require.Equal(t, link, o.create("vehicles_document_link", args))
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_documents_list", read)), &page))
	require.Len(t, page.Documents[0].Links, 1)
	require.Equal(t, link, page.Documents[0].Links[0].ID)
}

func checkGarageImportVehicleErrors(t *testing.T, o *mcpOwner, item uuid.UUID) {
	t.Helper()
	profile := map[string]any{
		"kind": testGarageAutomobile, testServiceRequestKey: "import-profile", testEnergyExpectedRevision: 0,
		"vin": "", "frameNumber": "", "modelYear": 2017,
	}
	args := map[string]any{"id": item, appointmentToolInput: profile}
	const conflict = `"code":"conflict"`
	const invalid = `"code":"validation_error"`
	o.fails("vehicles_profile_save", args, conflict)
	enableTestGarage(t, o)
	o.ok("vehicles_profile_preview", args)
	o.ok("vehicles_profile_save", args)
	profile[testServiceRequestKey] = "  import-profile "
	o.ok("vehicles_profile_save", args)
	profile["modelYear"] = 2018
	o.fails("vehicles_profile_save", args, conflict)
	profile[testServiceRequestKey] = "stale-import-profile"
	o.fails("vehicles_profile_save", args, conflict)
	o.fails("vehicles_profile_preview", args, conflict)
	for _, key := range []string{"", "   ", "\u2003", "abc\x00def", "\u2003" + strings.Repeat("x", 253)} {
		profile[testServiceRequestKey] = key
		o.fails("vehicles_profile_save", args, invalid)
	}
	o.fails("vehicles_valuation_save", map[string]any{"id": item, appointmentToolInput: map[string]any{
		testServiceRequestKey: "future-valuation", testEnergyExpectedRevision: 0,
		"date": "2999-01-01", "amountMinor": 1000, "source": "Future appraisal",
	}}, invalid)
	cable := o.create("items_create", map[string]any{"name": "Cable profile fixture"})
	group, err := o.a.repos.Groups.GroupByID(t.Context(), o.gid)
	require.NoError(t, err)
	cablesEnabled := true
	payload, err := json.Marshal(repo.GroupUpdate{Name: group.Name, Currency: group.Currency, CablesEnabled: &cablesEnabled})
	require.NoError(t, err)
	result := garageRequest(o, o.token, http.MethodPut, "/groups", "application/json", bytes.NewReader(payload))
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	o.ok("cables_profile_save", map[string]any{"id": cable, "dryRun": false, "input": map[string]any{
		testServiceRequestKey: "vehicle-cable-fixture", testEnergyExpectedRevision: 0,
		"profile": map[string]any{"kind": cables.Spool, "lengthEvidence": cables.Unknown},
	}})
	args["id"] = cable
	profile[testServiceRequestKey] = "cannot-enable-cable"
	o.fails("vehicles_profile_preview", args, conflict)
	o.fails("vehicles_profile_save", args, conflict)
}
