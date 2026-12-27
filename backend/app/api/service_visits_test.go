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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const serviceTestTitleKey = "title"
const testServiceRequestKey = "requestKey"
const serviceTestUnknownCost = "unknown"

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
		Title:          "First visit", Date: "2025-12-01", ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: serviceTestUnknownCost},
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
		serviceTestTitleKey: "First visit", "date": "2025-12-01", "payer": "current_owner", "costKind": serviceTestUnknownCost, testServiceRequestKey: "service-rest-mcp",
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

const (
	garageLogTool      = "vehicles_log_service"
	garageDeleteTool   = "vehicles_delete_service"
	garageGetVisitTool = "vehicles_get_service_visit"
	garageCodeWrite    = "codemode_write"
)

func TestGarageServiceMCPForeignConversion(t *testing.T) {
	const visitKey, costKindKey = "visit", "costKind"
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Foreign service cost"})
	write := func(record *repo.ServiceVisit, fields map[string]any, key string) repo.ServiceVisit {
		t.Helper()
		fields[testServiceRequestKey] = key
		args := map[string]any{"id": item, visitKey: fields}
		if record != nil {
			args["recordId"], fields["expectedRevision"] = record.ID, record.Revision
		}
		var result repo.ServiceVisit
		require.NoError(t, json.Unmarshal([]byte(o.ok(garageLogTool, args)), &result))
		return result
	}
	conversion := garage.CostAmount{Currency: "usd", Exponent: 2, Minor: 3725}
	saved := write(nil, map[string]any{
		serviceTestTitleKey: "Service abroad", "date": "2025-10-04", "payer": appointmentPayer,
		costKindKey: "actual", "currency": "cad", "totalMinor": 5000, "converted": conversion, "conversionSource": "Card receipt",
	}, "mcp-foreign-price")
	require.Equal(t, &conversion, saved.Converted)
	edited := write(&saved, map[string]any{serviceTestTitleKey: "Service abroad with updated title"}, "mcp-foreign-title")
	require.Equal(t, "cad", edited.Currency)
	require.Equal(t, &conversion, edited.Converted)
	require.Equal(t, "Card receipt", edited.ConversionSource)
	conversion.Minor = 3800
	changed := write(&edited, map[string]any{
		costKindKey: "actual", "currency": "cad", "totalMinor": 5100, "converted": conversion, "conversionSource": "Corrected receipt",
	}, "mcp-foreign-corrected-price")
	require.Equal(t, &conversion, changed.Converted)
	require.Equal(t, "Corrected receipt", changed.ConversionSource)
}

func TestGarageServiceDeleteOAuthScopes(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Scoped service fixture"})
	grant := func(scope string) string {
		b := newMCPBrowser(t, o.r)
		return b.tokens(b.consent(o.token, scope)).AccessToken
	}
	reader := grant(oauth.ScopeInventoryRead)
	writer := grant(oauth.ScopeInventoryWrite)
	deleter := grant(oauth.ScopeInventoryDelete)
	newVisit := func(key string) repo.ServiceVisit {
		t.Helper()
		out, failed := o.callAs(writer, garageLogTool, map[string]any{"id": item, "visit": map[string]any{
			serviceTestTitleKey: "OAuth fixture", "date": "2025-12-01", "payer": "current_owner", "costKind": serviceTestUnknownCost, testServiceRequestKey: key,
		}})
		require.False(t, failed, out)
		var v repo.ServiceVisit
		require.NoError(t, json.Unmarshal([]byte(out), &v))
		require.NotEqual(t, uuid.Nil, v.ID)
		return v
	}
	direct := newVisit("direct")
	mode := newVisit("code-mode")
	deleteArgs := func(v repo.ServiceVisit) map[string]any {
		return map[string]any{"id": item, "recordId": v.ID, testServiceRequestKey: v.ID.String(), "expectedRevision": v.Revision}
	}
	modeBody, err := json.Marshal(deleteArgs(mode))
	require.NoError(t, err)
	code := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", garageDeleteTool, modeBody)}

	for _, token := range []string{reader, writer} {
		_, denied := o.callRaw(token, garageDeleteTool, deleteArgs(direct))
		require.Contains(t, denied, "error")
		_, denied = o.callRaw(token, garageCodeWrite, code)
		if _, unavailable := denied["error"]; !unavailable {
			out, failed := o.callAs(token, garageCodeWrite, code)
			require.True(t, failed, out)
			require.Contains(t, out, "is not available")
		}
	}
	out, failed := o.callAs(deleter, garageDeleteTool, deleteArgs(direct))
	require.False(t, failed, out)
	require.Contains(t, out, direct.ID.String())
	out, failed = o.callAs(deleter, garageCodeWrite, code)
	require.False(t, failed, out)
	require.Contains(t, out, mode.ID.String())
	for _, v := range []repo.ServiceVisit{direct, mode} {
		out, failed = o.callAs(reader, garageGetVisitTool, map[string]any{"id": item, "recordId": v.ID})
		require.True(t, failed, out)
	}
}

func TestGarageMCPPartialEditPreservesVisitDetails(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "MCP visit edits"})
	evidence, err := o.a.repos.Attachments.CreateExternalLink(t.Context(), item, "https://example.test/invoice", "Receipt", repo.MimeTypeLinkURL, attachment.TypeManual)
	require.NoError(t, err)

	args := map[string]any{"id": item, "visit": map[string]any{
		serviceTestTitleKey: "Original", "date": "2025-12-01", "payer": "current_owner", "costKind": "actual",
		"currency": "usd", "totalMinor": 10000, testServiceRequestKey: "original", "notes": "Visit notes",
		"lines": []map[string]any{{"operationKey": "engine_oil.replace", "operationRevision": 1, "amountMinor": 4000,
			"notes": "Original line", "answers": map[string]any{"product": map[string]any{"value": "Fixture oil"}}}},
		"evidence": []map[string]any{{"attachmentId": evidence.ID, "kind": "receipt"}},
	}}
	var before, after repo.ServiceVisit
	require.NoError(t, json.Unmarshal([]byte(o.ok(garageLogTool, args)), &before))
	require.Len(t, before.Lines, 1)
	require.Len(t, before.Evidence, 1)
	patch := map[string]any{"id": item, "recordId": before.ID, "visit": map[string]any{
		serviceTestTitleKey: "Corrected title", "expectedRevision": before.Revision, testServiceRequestKey: "title-change",
	}}
	saved := o.ok(garageLogTool, patch)
	require.JSONEq(t, saved, o.ok(garageLogTool, patch))
	require.JSONEq(t, saved, o.ok(garageGetVisitTool, map[string]any{"id": item, "recordId": before.ID}))
	require.NoError(t, json.Unmarshal([]byte(saved), &after))
	require.Equal(t, "Corrected title", after.Title)
	require.Equal(t, before.Notes, after.Notes)
	require.Equal(t, before.ServiceCost, after.ServiceCost)
	require.Equal(t, before.Lines, after.Lines)
	require.Equal(t, before.Evidence, after.Evidence)
}

func TestGarageServiceDirectoryMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Custom equipment"})
	const costKind = "costKind"
	const visitArgument = "visit"
	const key = "custom.seal.inspect"
	settings := map[string]any{
		testServiceRequestKey: "custom-op",
		"definition": map[string]any{"key": key, "label": "Inspect door seal", "component": "door_seal",
			"category": "body", "action": "inspect", "effect": "inspection_recorded"},
	}
	args := map[string]any{testScheduleSettings: settings}
	response := o.ok("vehicles_service_operation_save", args)
	require.JSONEq(t, response, o.ok("vehicles_service_operation_save", args))
	var operation repo.ServiceOperation
	require.NoError(t, json.Unmarshal([]byte(response), &operation))
	require.Equal(t, key, operation.Key)
	require.NotNil(t, operation.Fields)
	require.Empty(t, operation.Fields)
	var operations []repo.ServiceOperation
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_service_operations", map[string]any{
		"id": item, "customOnly": true,
	})), &operations))
	require.Equal(t, []repo.ServiceOperation{operation}, operations)

	roleArgs := map[string]any{"id": item, testScheduleSettings: map[string]any{
		testServiceRequestKey: "seal-role", "name": "Left door seal", "component": operation.Component, "position": "left",
	}}
	response = o.ok("vehicles_equipment_role_save", roleArgs)
	require.JSONEq(t, response, o.ok("vehicles_equipment_role_save", roleArgs))
	var role repo.ServiceRole
	require.NoError(t, json.Unmarshal([]byte(response), &role))
	require.Equal(t, "left", role.Position)
	require.Equal(t, operation.Component, role.Component)
	require.JSONEq(t, "["+response+"]", o.ok("vehicles_equipment_roles", map[string]any{"id": item}))
	other := o.create("items_create", map[string]any{"name": "Other equipment"})
	require.JSONEq(t, "[]", o.ok("vehicles_equipment_roles", map[string]any{"id": other}))
	o.ok(garageLogTool, map[string]any{"id": item, visitArgument: map[string]any{
		testServiceRequestKey: "seal-visit", serviceTestTitleKey: "Seal inspection", "date": "2025-11-21",
		testGarageImportPayer: appointmentPayer, costKind: serviceTestUnknownCost,
		"lines": []map[string]any{{"operationKey": key, "operationRevision": operation.Revision, "roleId": role.ID}},
	}})
}
