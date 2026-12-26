package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	appointmentCancelTool = "vehicles_service_appointment_cancel"
	appointmentReadTool   = "vehicles_service_appointments"
	appointmentInspection = "vehicle.inspect"
	appointmentPayer      = "current_owner"
	testAppointmentDay    = "2026-12-25"
	appointmentToolInput  = "settings"
)

func TestServiceAppointmentsRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Appointment scope fixture"})
	occurrence := createAppointmentTarget(t, o, item)
	root := "/api/v1/entities/" + item.String() + "/appointments"
	in := repo.ServiceAppointmentUpdate{
		Name: "Inspection at the shop", ScheduledDate: testAppointmentDay,
		Targets: []garage.ServiceOccurrenceKey{occurrence}, RequestKey: "app-api-book",
	}
	response := appointmentRequest(t, o, http.MethodPost, root, o.gid, in)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	var booked repo.ServiceAppointmentView
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &booked))

	readArgs := map[string]any{"id": item, scheduleTestRecord: booked.ID}
	rest := appointmentRequest(t, o, http.MethodGet, root+"/"+booked.ID.String(), o.gid, nil)
	require.Equal(t, http.StatusOK, rest.Code, rest.Body.String())
	require.JSONEq(t, rest.Body.String(), o.ok(appointmentReadTool, readArgs))
	args, err := json.Marshal(readArgs)
	require.NoError(t, err)
	code := fmt.Sprintf("return call('%s', %s);", appointmentReadTool, args)
	require.Contains(t, o.ok("codemode_read", map[string]any{"code": code}), booked.ID.String())

	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Another appointment collection", o.uid)
	require.NoError(t, err)
	blocked := appointmentRequest(t, o, http.MethodGet, root+"/"+booked.ID.String(), other.ID, nil)
	require.Equal(t, http.StatusNotFound, blocked.Code, blocked.Body.String())
	wrongItem := o.create("items_create", map[string]any{"name": "Unrelated maintenance host"})
	in.RequestKey = "foreign-appointment-target"
	wrong := appointmentRequest(t, o, http.MethodPost, "/api/v1/entities/"+wrongItem.String()+"/appointments", o.gid, in)
	require.Equal(t, http.StatusConflict, wrong.Code, wrong.Body.String())

	oldEntry := appointmentRequest(t, o, http.MethodPut, "/api/v1/maintenance/"+booked.EntryID.String(), o.gid,
		map[string]any{"name": booked.Name, "completedDate": testAppointmentDay, "scheduledDate": testAppointmentDay, "cost": "0"})
	require.Equal(t, http.StatusConflict, oldEntry.Code, oldEntry.Body.String())
	out, failed := o.callAs(o.token, "items_maintenance_complete", map[string]any{"id": booked.EntryID, "completedDate": testAppointmentDay})
	require.True(t, failed, out)
	require.Contains(t, out, "open the Garage appointment")
	out, failed = o.callAs(o.token, "items_maintenance_delete", map[string]any{"id": booked.EntryID})
	require.True(t, failed, out)
	require.Contains(t, out, "open the Garage appointment")
	require.Contains(t, out, `"code":"conflict"`)

	completedOn := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	complete := repo.ServiceAppointmentCompletion{
		ExpectedRevision: booked.Revision, RequestKey: "rest-complete-booking",
		Visit: repo.ServiceVisitInput{Title: booked.Name, Date: completedOn,
			ServiceCost: garage.ServiceCost{Payer: appointmentPayer, CostKind: serviceTestUnknownCost},
			Lines:       []repo.ServiceLineInput{{OperationKey: appointmentInspection, OperationRevision: 1}}},
		Performed: []repo.AppointmentPerformedWork{{TargetID: booked.Targets[0].ID, LineIndex: 0}},
	}
	preview := appointmentRequest(t, o, http.MethodPost, root+"/"+booked.ID.String()+"/complete/preview", o.gid, complete)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	finished := appointmentRequest(t, o, http.MethodPost, root+"/"+booked.ID.String()+"/complete", o.gid, complete)
	require.Equal(t, http.StatusOK, finished.Code, finished.Body.String())
	var visit repo.ServiceVisit
	require.NoError(t, json.Unmarshal(finished.Body.Bytes(), &visit))
	require.Equal(t, booked.EntryID, visit.EntryID)
	closed := appointmentRequest(t, o, http.MethodGet, root+"/"+booked.ID.String(), o.gid, nil)
	require.Equal(t, http.StatusOK, closed.Code, closed.Body.String())
	require.JSONEq(t, closed.Body.String(), o.ok(appointmentReadTool, readArgs))
	require.Contains(t, closed.Body.String(), "performed")
}

func TestServiceAppointmentCancellationOAuthScopes(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Appointment permission fixture"})
	occurrence := createAppointmentTarget(t, o, item)
	grant := func(scope string) string {
		browser := newMCPBrowser(t, o.r)
		return browser.tokens(browser.consent(o.token, scope)).AccessToken
	}
	reader, writer, deleter := grant(oauth.ScopeInventoryRead), grant(oauth.ScopeInventoryWrite), grant(oauth.ScopeInventoryDelete)
	book := func(token, key string) (string, bool) {
		return o.callAs(token, "vehicles_service_appointment_save", map[string]any{
			"id": item, appointmentToolInput: repo.ServiceAppointmentUpdate{
				Name: "Inspection reservation", ScheduledDate: testAppointmentDay, Targets: []garage.ServiceOccurrenceKey{occurrence}, RequestKey: key,
			},
		})
	}
	bookArgs := func(id uuid.UUID) map[string]any {
		return map[string]any{"id": item, scheduleTestRecord: id, appointmentToolInput: repo.ServiceCommand{
			ExpectedRevision: 1, RequestKey: id.String(),
		}}
	}
	first, failed := book(writer, "direct-appointment")
	require.False(t, failed, first)
	var booked repo.ServiceAppointmentView
	require.NoError(t, json.Unmarshal([]byte(first), &booked))
	args, err := json.Marshal(bookArgs(booked.ID))
	require.NoError(t, err)
	code := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", appointmentCancelTool, args)}
	for _, token := range []string{reader, writer} {
		_, denied := o.callRaw(token, appointmentCancelTool, bookArgs(booked.ID))
		require.Contains(t, denied, "error")
		_, denied = o.callRaw(token, garageCodeWrite, code)
		if _, unavailable := denied["error"]; !unavailable {
			out, failed := o.callAs(token, garageCodeWrite, code)
			require.True(t, failed, out)
			require.Contains(t, out, "is not available")
		}
	}
	out, failed := o.callAs(deleter, garageCodeWrite, code)
	require.False(t, failed, out)
	require.Contains(t, out, "cancelled")

	second, failed := book(writer, "second-appointment")
	require.False(t, failed, second)
	require.NoError(t, json.Unmarshal([]byte(second), &booked))
	out, failed = o.callAs(deleter, appointmentCancelTool, bookArgs(booked.ID))
	require.False(t, failed, out)
	require.Contains(t, out, "cancelled")
}

func appointmentRequest(t *testing.T, o *mcpOwner, method, url string, tenant uuid.UUID, body any) *httptest.ResponseRecorder {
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

func createAppointmentTarget(t *testing.T, o *mcpOwner, item uuid.UUID) garage.ServiceOccurrenceKey {
	t.Helper()
	const baselineDay = "2025-01-01"
	root := "/api/v1/entities/" + item.String() + "/schedules"
	planResponse := appointmentRequest(t, o, http.MethodPost, root, o.gid, repo.SchedulePlanUpdate{
		RequestKey:           "appointment-api-plan",
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Preventive", Basis: garage.ServicePlanPreventive, Enabled: true},
	})
	require.Equal(t, http.StatusCreated, planResponse.Code, planResponse.Body.String())
	var plan services.ScheduleWriteResult
	require.NoError(t, json.Unmarshal(planResponse.Body.Bytes(), &plan))
	rule := appointmentRequest(t, o, http.MethodPost, root+"/"+plan.ID.String()+"/rules", o.gid, repo.ScheduleRuleUpdate{
		RequestKey: "appointment-api-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Inspection", Target: garage.ServiceTarget{Operation: appointmentInspection, Effect: "inspection_recorded"},
			OperationRevision: 1, Mode: "rolling", Confirmed: true,
			Baseline: garage.ServiceDateRange{Earliest: baselineDay, Latest: baselineDay},
			Limits:   []repo.ScheduleLimitSettings{{Variant: "subsequent", Months: 12}},
		},
	})
	require.Equal(t, http.StatusCreated, rule.Code, rule.Body.String())
	response := appointmentRequest(t, o, http.MethodGet, root, o.gid, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var status repo.ServiceScheduleSnapshot
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &status))
	require.Len(t, status.Statuses, 1)
	return status.Statuses[0].Occurrence
}
