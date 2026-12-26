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
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	scheduleStatusTool = "vehicles_component_status"
	schedulePlanTool   = "vehicles_service_plan_save"
	scheduleDeleteTool = "vehicles_service_plan_delete"
	scheduleTestRecord = "recordId"
)

func TestServiceSchedulesRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Schedule target without a vehicle profile"})
	path := "/api/v1/entities/" + item.String() + "/schedules"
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
	newPlan := repo.SchedulePlanUpdate{SchedulePlanSettings: repo.SchedulePlanSettings{
		Name: "Preventive", Basis: garage.ServicePlanPreventive, Enabled: true,
	}, RequestKey: "test-plan"}
	written := do(http.MethodPost, path, newPlan, o.gid)
	require.Equal(t, http.StatusCreated, written.Code, written.Body.String())
	require.Equal(t, "private, no-store", written.Header().Get("Cache-Control"))
	var plan services.ScheduleWriteResult
	require.NoError(t, json.Unmarshal(written.Body.Bytes(), &plan))
	rulePath := path + "/" + plan.ID.String() + "/rules"
	rule := repo.ScheduleRuleUpdate{ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
		Name: "Recurring service", Target: garage.ServiceTarget{Operation: "vehicle.inspect", Effect: "inspection_recorded"},
		OperationRevision: 1, Mode: "rolling", Confirmed: true, Baseline: garage.ServiceDateRange{Earliest: "2025-01-01", Latest: "2025-01-01"},
		Limits: []repo.ScheduleLimitSettings{{Variant: "subsequent", Months: 12}},
	}, RequestKey: "first-rule"}
	reviewed := do(http.MethodPost, rulePath+"/preview", rule, o.gid)
	require.Equal(t, http.StatusOK, reviewed.Code, reviewed.Body.String())
	before := do(http.MethodGet, path, nil, o.gid)
	require.NotContains(t, before.Body.String(), rule.Name)
	saved := do(http.MethodPost, rulePath, rule, o.gid)
	require.Equal(t, http.StatusCreated, saved.Code, saved.Body.String())
	status := do(http.MethodGet, path, nil, o.gid)
	require.Equal(t, http.StatusOK, status.Code, status.Body.String())
	require.Equal(t, "private, no-store", status.Header().Get("Cache-Control"))
	require.JSONEq(t, status.Body.String(), o.ok(scheduleStatusTool, map[string]any{"id": item.String()}))
	code := fmt.Sprintf("return call('%s', {id: '%s'});", scheduleStatusTool, item)
	require.Contains(t, o.ok("codemode_read", map[string]any{"code": code}), rule.Name)
	upcoming := do(http.MethodGet, "/api/v1/garage/upcoming-maintenance", nil, o.gid)
	require.Equal(t, http.StatusOK, upcoming.Code, upcoming.Body.String())
	require.Contains(t, upcoming.Body.String(), item.String())

	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other schedule collection", o.uid)
	require.NoError(t, err)
	blocked := do(http.MethodGet, path, nil, other.ID)
	require.Equal(t, http.StatusNotFound, blocked.Code, blocked.Body.String())
	stale := do(http.MethodDelete, path+"/"+plan.ID.String()+"?requestKey=delete-plan&expectedRevision=1", nil, o.gid)
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body.String())
	deleted := do(http.MethodDelete, path+"/"+plan.ID.String()+"?requestKey=delete-plan&expectedRevision=2", nil, o.gid)
	require.Equal(t, http.StatusOK, deleted.Code, deleted.Body.String())
}

func TestServiceScheduleDestructiveOAuthScopes(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Scoped schedule fixture"})
	grant := func(scope string) string {
		b := newMCPBrowser(t, o.r)
		return b.tokens(b.consent(o.token, scope)).AccessToken
	}
	reader, writer, deleter := grant(oauth.ScopeInventoryRead), grant(oauth.ScopeInventoryWrite), grant(oauth.ScopeInventoryDelete)
	createArgs := func(name string) map[string]any {
		return map[string]any{"id": item, "settings": map[string]any{"name": name, "basis": "preventive", "enabled": true, "requestKey": name}}
	}
	_, readDenied := o.callRaw(reader, schedulePlanTool, createArgs("read-cannot-save"))
	require.Contains(t, readDenied, "error")
	newPlan := func(name string) uuid.UUID {
		t.Helper()
		out, failed := o.callAs(writer, schedulePlanTool, createArgs(name))
		require.False(t, failed, out)
		var result services.ScheduleWriteResult
		require.NoError(t, json.Unmarshal([]byte(out), &result))
		return result.ID
	}
	direct, mode := newPlan("direct plan deletion"), newPlan("code-mode plan deletion")
	deleteArgs := func(id uuid.UUID) map[string]any {
		return map[string]any{"id": item, scheduleTestRecord: id, "settings": map[string]any{"expectedRevision": 1, "requestKey": id.String()}}
	}
	args, err := json.Marshal(deleteArgs(mode))
	require.NoError(t, err)
	code := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", scheduleDeleteTool, args)}
	for _, token := range []string{reader, writer} {
		_, denied := o.callRaw(token, scheduleDeleteTool, deleteArgs(direct))
		require.Contains(t, denied, "error")
		_, denied = o.callRaw(token, garageCodeWrite, code)
		if _, unavailable := denied["error"]; !unavailable {
			out, failed := o.callAs(token, garageCodeWrite, code)
			require.True(t, failed, out)
			require.Contains(t, out, "is not available")
		}
	}
	out, failed := o.callAs(deleter, scheduleDeleteTool, deleteArgs(direct))
	require.False(t, failed, out)
	require.Contains(t, out, direct.String())
	out, failed = o.callAs(deleter, garageCodeWrite, code)
	require.False(t, failed, out)
	require.Contains(t, out, mode.String())
	out, failed = o.callAs(reader, scheduleStatusTool, map[string]any{"id": item})
	require.False(t, failed, out)
	require.NotContains(t, out, direct.String())
	require.NotContains(t, out, mode.String())
}
