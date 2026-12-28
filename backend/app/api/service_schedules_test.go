package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	scheduleStatusTool    = "vehicles_component_status"
	schedulePlanTool      = "vehicles_service_plan_save"
	scheduleDeleteTool    = "vehicles_service_plan_delete"
	scheduleTestRecord    = "recordId"
	testSubsequentVariant = "subsequent"
	testScheduleSettings  = "settings"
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
		Limits: []repo.ScheduleLimitSettings{{Variant: testSubsequentVariant, Months: 12}},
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

	// Emulate plans saved before the aggregate budget was enforced.
	plans := make([]*ent.SchedulePlanCreate, 0, 31)
	for n := range 31 {
		plans = append(plans, o.a.db.SchedulePlan.Create().SetEntityID(item).SetName(fmt.Sprintf("Legacy plan %d", n)).
			SetBasis(string(garage.ServicePlanPreventive)).SetEnabled(true))
	}
	require.NoError(t, o.a.db.SchedulePlan.CreateBulk(plans...).Exec(t.Context()))
	status = do(http.MethodGet, path, nil, o.gid)
	require.Equal(t, http.StatusOK, status.Code, status.Body.String())
	var limited repo.ServiceScheduleSnapshot
	require.NoError(t, json.Unmarshal(status.Body.Bytes(), &limited))
	require.True(t, limited.ProjectionLimited)
	require.Len(t, limited.Plans, 30)
	require.Empty(t, limited.Statuses)
	require.JSONEq(t, status.Body.String(), o.ok(scheduleStatusTool, map[string]any{"id": item.String()}))
	upcoming = do(http.MethodGet, "/api/v1/garage/upcoming-maintenance", nil, o.gid)
	require.Equal(t, http.StatusOK, upcoming.Code, upcoming.Body.String())
	var page repo.ServiceUpcomingPage
	require.NoError(t, json.Unmarshal(upcoming.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	require.True(t, page.Items[0].ProjectionLimited)
	var mcpItem repo.ServiceUpcomingItem
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_upcoming_maintenance", map[string]any{"id": item.String()})), &mcpItem))
	require.Equal(t, item, mcpItem.ItemID)
	require.True(t, mcpItem.ProjectionLimited)
	require.Empty(t, mcpItem.Upcoming)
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

func TestScheduleRuleLimitValidationRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Service interval fixture"})
	plan := o.create("vehicles_service_plan_save", map[string]any{
		"id": item, testScheduleSettings: map[string]any{"name": "Intervals", "basis": string(garage.ServicePlanManufacturer), "enabled": true, testServiceRequestKey: "limit-plan"},
	})
	meter := o.create("meters_save", map[string]any{"id": item, testScheduleSettings: map[string]any{
		"name": "Engine hours", testUsageDimension: "duration", "mode": "counter", "displayUnit": "h", testServiceRequestKey: "limit-meter",
	}})
	root := "/api/v1/entities/" + item.String() + "/schedules"
	rules := root + "/" + plan.String() + "/rules"
	do := func(method, path string, body any, status int) []byte {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", o.gid.String())
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		return res.Body.Bytes()
	}
	in := repo.ScheduleRuleUpdate{RequestKey: "valid-limit-rule", ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
		Name: "Engine oil", Mode: "rolling", Confirmed: true, OperationRevision: 1,
		Target: garage.ServiceTarget{Operation: "engine_oil.replace", Effect: "fluid_exchanged"},
		Limits: []repo.ScheduleLimitSettings{
			{Variant: "initial", MeterID: &meter, Unit: "h", Amount: "8"},
			{Variant: testSubsequentVariant, MeterID: &meter, Unit: "h", Amount: "50"},
			{Variant: "severe_initial", MeterID: &meter, Unit: "h", Amount: "5"},
			{Variant: "severe_subsequent", MeterID: &meter, Unit: "h", Amount: "25"},
		},
	}}
	var meterQueries atomic.Int64
	o.a.db.UsageMeter.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			meterQueries.Add(1)
			return next.Query(ctx, q)
		})
	}))
	before := do(http.MethodGet, root, nil, http.StatusOK)
	preview := do(http.MethodPost, rules+"/preview", in, http.StatusOK)
	var projected repo.ServiceScheduleSnapshot
	require.NoError(t, json.Unmarshal(preview, &projected))
	require.Len(t, projected.Plans, 1)
	require.Len(t, projected.Plans[0].Rules, 1)
	require.Len(t, projected.Plans[0].Rules[0].Limits, repo.MaxScheduleLimitVariants)
	require.Positive(t, meterQueries.Load(), "valid preview exercises meter resolution")
	require.JSONEq(t, string(before), string(do(http.MethodGet, root, nil, http.StatusOK)), "preview leaves no writes")

	var created struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(t, json.Unmarshal(do(http.MethodPost, rules, in, http.StatusCreated), &created))
	require.NotEqual(t, uuid.Nil, created.ID)
	editPath := rules + "/" + created.ID.String()
	mcpArgs := func(payload repo.ScheduleRuleUpdate, edit bool) map[string]any {
		args := map[string]any{"id": item, "planId": plan, testScheduleSettings: payload}
		if edit {
			args["recordId"] = created.ID
		}
		return args
	}
	validEdit := in
	validEdit.ExpectedRevision, validEdit.RequestKey = 1, "valid-limit-preview-edit"
	require.Contains(t, o.ok("vehicles_service_rule_preview", mcpArgs(validEdit, true)), "severe_subsequent")
	browser := newMCPBrowser(t, o.r)
	reader := browser.tokens(browser.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	beforePreview := do(http.MethodGet, root, nil, http.StatusOK)
	reminderRunsBefore, err := o.a.db.GarageReminderRun.Query().Count(t.Context())
	require.NoError(t, err)
	previewArgs := mcpArgs(validEdit, true)
	rawSettings, err := json.Marshal(validEdit)
	require.NoError(t, err)
	var keyless map[string]any
	require.NoError(t, json.Unmarshal(rawSettings, &keyless))
	delete(keyless, testServiceRequestKey)
	previewArgs[testScheduleSettings] = keyless
	asReader, failed := o.callAs(reader, "vehicles_service_rule_preview", previewArgs)
	require.False(t, failed, asReader)
	require.Contains(t, asReader, "severe_subsequent")
	_, denied := o.callRaw(reader, "vehicles_service_rule_save", mcpArgs(validEdit, true))
	require.Contains(t, denied, "error")
	require.JSONEq(t, string(beforePreview), string(do(http.MethodGet, root, nil, http.StatusOK)))
	reminderRunsAfter, err := o.a.db.GarageReminderRun.Query().Count(t.Context())
	require.NoError(t, err)
	require.Equal(t, reminderRunsBefore, reminderRunsAfter)
	stored := do(http.MethodGet, root, nil, http.StatusOK)

	for _, tc := range []struct {
		name     string
		wantREST string
		wantMCP  string
		variants []string
	}{
		{"above cap", "use at most 4 interval variants", "maxItems: array length 5 is greater than 4", []string{"initial", testSubsequentVariant, "severe_initial", "severe_subsequent", "initial"}},
		{"duplicate", "interval variants must be unique", "interval variants must be unique", []string{testSubsequentVariant, testSubsequentVariant}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := in
			missingMeter := uuid.New()
			bad.Limits = nil
			for _, variant := range tc.variants {
				bad.Limits = append(bad.Limits, repo.ScheduleLimitSettings{Variant: variant, MeterID: &missingMeter, Unit: "h", Amount: "50"})
			}
			bad.RequestKey = "invalid-" + tc.name
			meterQueries.Store(0)
			mcpReject := func(tool string, edit bool) {
				t.Helper()
				out, failed := o.callAs(o.token, tool, mcpArgs(bad, edit))
				require.True(t, failed, out)
				require.Contains(t, out, tc.wantMCP)
			}
			require.Contains(t, string(do(http.MethodPost, rules, bad, http.StatusBadRequest)), tc.wantREST)
			require.Contains(t, string(do(http.MethodPost, rules+"/preview", bad, http.StatusBadRequest)), tc.wantREST)
			mcpReject("vehicles_service_rule_save", false)
			mcpReject("vehicles_service_rule_preview", false)
			bad.ExpectedRevision = 1
			require.Contains(t, string(do(http.MethodPut, editPath, bad, http.StatusBadRequest)), tc.wantREST)
			require.Contains(t, string(do(http.MethodPost, editPath+"/preview", bad, http.StatusBadRequest)), tc.wantREST)
			mcpReject("vehicles_service_rule_save", true)
			mcpReject("vehicles_service_rule_preview", true)
			require.Zero(t, meterQueries.Load(), "invalid input must not resolve a meter")
			require.JSONEq(t, string(stored), string(do(http.MethodGet, root, nil, http.StatusOK)))
		})
	}
	validEdit.RequestKey = "valid-limit-save-edit"
	require.Contains(t, o.ok("vehicles_service_rule_save", mcpArgs(validEdit, true)), created.ID.String())
}
