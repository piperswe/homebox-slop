package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	keyDescription       = "description"
	dayKey               = "scheduledDate"
	keyCompletedDate     = "completedDate"
	maintenanceQuery     = "maintenance_query"
	maintenanceComplete  = "items_maintenance_complete"
	maintenanceStatusKey = "status"
	maintenanceUpdate    = "items_maintenance_update"
)

func TestMCPMaintenanceWorkflow(t *testing.T) {
	o := newMCPOwner(t)
	item := o.item("Filter", o.location("Hall", uuid.Nil))
	create := func() uuid.UUID {
		return o.create("items_maintenance_create", map[string]any{
			"id": item, "name": "Replace", dayKey: "2024-01-03", "cost": 12.5, keyDescription: "Size A",
		})
	}
	first, second := create(), create()
	if first.String() > second.String() {
		first, second = second, first
	}
	future := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	undated := o.create("items_maintenance_create", map[string]any{"id": item, "name": "Plan", keyCompletedDate: future})
	for i, id := range []uuid.UUID{first, second, undated} {
		var result struct {
			Total   int
			HasMore bool
			Entries []repo.MaintenanceEntryWithDetails
		}
		raw := o.ok(maintenanceQuery, map[string]any{maintenanceStatusKey: "scheduled", "pageSize": 1, "page": i + 1})
		require.NoError(t, json.Unmarshal([]byte(raw), &result))
		require.Equal(t, 3, result.Total)
		require.Equal(t, i < 2, result.HasMore)
		require.Len(t, result.Entries, 1)
		require.Equal(t, id, result.Entries[0].ID)
		require.Equal(t, item, result.Entries[0].ItemID)
	}
	o.fails(maintenanceQuery, map[string]any{"pageSize": 501}, "pageSize")
	o.fails(maintenanceQuery, map[string]any{maintenanceStatusKey: "open"}, "status")
	const hugePage = "9223372036854775808"
	o.fails(maintenanceQuery, map[string]any{"page": json.Number(hugePage)}, "validation_error")
	var empty struct {
		Page    int
		HasMore bool
		Entries []repo.MaintenanceEntryWithDetails
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok(maintenanceQuery, map[string]any{"page": 50})), &empty))
	require.Equal(t, 50, empty.Page)
	require.Empty(t, empty.Entries)
	require.False(t, empty.HasMore)
	o.fails(maintenanceComplete, map[string]any{"id": "invalid", keyCompletedDate: "2024-01-05"}, "validation_error")
	for _, date := range []string{"0001-01-01", "0050-01-01", "2024-02-31", "2024-01-02T00:00:00Z", "01/02/2024", future} {
		o.fails(maintenanceComplete, map[string]any{"id": first, keyCompletedDate: date}, "UTC")
	}
	require.NotContains(t, o.ok(maintenanceQuery, map[string]any{maintenanceStatusKey: "completed"}), first.String())
	args := map[string]any{"id": first, keyCompletedDate: "2024-01-05"}
	other, err := o.a.services.User.Login(t.Context(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err)
	raw, failed := o.callAs(other.Raw, maintenanceQuery, nil)
	require.False(t, failed)
	require.NotContains(t, raw, first.String())
	foreign, failed := o.callAs(other.Raw, maintenanceComplete, args)
	require.True(t, failed)
	missing, failed := o.callAs(o.token, maintenanceComplete, map[string]any{"id": uuid.New(), keyCompletedDate: "2024-01-05"})
	require.True(t, failed)
	require.Contains(t, missing, "not_found")
	require.JSONEq(t, missing, foreign)

	o.fails(maintenanceComplete, map[string]any{"id": undated, keyCompletedDate: "2024-01-05"}, future)
	require.Contains(t, o.ok(maintenanceComplete, args), first.String())
	o.fails(maintenanceComplete, map[string]any{"id": first, keyCompletedDate: "2024-01-06"}, "conflict")
	var done struct {
		Entries []repo.MaintenanceEntryWithDetails
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok(maintenanceQuery, map[string]any{maintenanceStatusKey: "completed"})), &done))
	require.Len(t, done.Entries, 1)
	entry := done.Entries[0]
	require.Equal(t, first, entry.ID)
	require.Equal(t, "2024-01-05", entry.CompletedDate.String())
	require.Equal(t, "2024-01-03", entry.ScheduledDate.String())
	require.Equal(t, "Size A", entry.Description)
	require.Equal(t, "Replace", entry.Name)
	require.InDelta(t, 12.5, entry.Cost, 0.001)
	require.Contains(t, o.ok(maintenanceComplete, map[string]any{"id": second, keyCompletedDate: "0100-01-01"}), "0100-01-01")
}

func TestMCPMaintenanceReadOnly(t *testing.T) {
	for _, readonly := range []bool{true, false} {
		_, r, token, _ := newMCPTestRouter(t, func(c *config.Config) { c.MCP.Readonly = readonly })
		if !readonly {
			b := newMCPBrowser(t, r)
			token = b.tokens(b.consent(token)).AccessToken
		}
		list := mcpPost(r, token, mcpListTools).Body.String()
		require.Contains(t, list, maintenanceQuery)
		require.NotContains(t, list, maintenanceComplete)
		require.NotContains(t, list, maintenanceUpdate)
		require.Contains(t, list, "vehicles_service_rule_preview")
		require.NotContains(t, list, "vehicles_service_rule_save")
	}
}

func TestMCPMaintenancePatchKeepsEntryIdentityAndStatus(t *testing.T) {
	o := newMCPOwner(t)
	item := o.item("Maintenance patch fixture", uuid.Nil)
	const (
		update = maintenanceUpdate
		cost   = "cost"
		name   = "name"
	)
	id := o.create("items_maintenance_create", map[string]any{
		"id": item, name: "Initial maintenance", dayKey: "2025-03-16", cost: 18.75, keyDescription: "First note",
	})
	current := func(status string) repo.MaintenanceEntryWithDetails {
		t.Helper()
		var listed struct {
			Entries []repo.MaintenanceEntryWithDetails
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok(maintenanceQuery, map[string]any{maintenanceStatusKey: status})), &listed))
		require.Len(t, listed.Entries, 1)
		require.Equal(t, id, listed.Entries[0].ID)
		require.Equal(t, item, listed.Entries[0].ItemID)
		return listed.Entries[0]
	}
	o.ok(update, map[string]any{"id": id, cost: 0, keyDescription: "Updated note"})
	scheduled := current("scheduled")
	require.Zero(t, scheduled.Cost)
	require.Equal(t, "Updated note", scheduled.Description)
	require.Equal(t, "Initial maintenance", scheduled.Name)
	require.Equal(t, "2025-03-16", scheduled.ScheduledDate.String())
	require.Empty(t, scheduled.CompletedDate.String())

	for _, patch := range []map[string]any{
		{}, {dayKey: nil}, {dayKey: "2025-02-31"}, {cost: nil, keyDescription: "Do not overwrite"}, {name: "   "},
	} {
		patch["id"] = id
		o.fails(update, patch, "validation_error")
		require.Equal(t, scheduled, current("scheduled"))
	}
	o.ok(update, map[string]any{"id": id, keyCompletedDate: "2025-03-17", dayKey: nil})
	require.Equal(t, "2025-03-17", current("completed").CompletedDate.String())
	require.Empty(t, current("completed").ScheduledDate.String())
	o.ok(update, map[string]any{"id": id, dayKey: "2025-03-18", keyCompletedDate: nil})
	require.Equal(t, "2025-03-18", current("scheduled").ScheduledDate.String())

	other, err := o.a.services.User.Login(t.Context(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err)
	foreign, failed := o.callAs(other.Raw, update, map[string]any{"id": id, cost: 19})
	require.True(t, failed)
	missing, failed := o.callAs(o.token, update, map[string]any{"id": uuid.New(), cost: 19})
	require.True(t, failed)
	require.Contains(t, missing, "not_found")
	require.JSONEq(t, missing, foreign)
	require.Contains(t, mcpPost(o.r, o.token, mcpListTools).Body.String(), update)
	require.Contains(t, o.ok("codemode_write", map[string]any{
		"code": `return listTools("items_maintenance_update").map(tool => tool.name);`,
	}), update)
	o.ok("codemode_write", map[string]any{
		"code": `return tools.items_maintenance_update({id: "` + id.String() + `", description: ""});`,
	})
	require.Empty(t, current("scheduled").Description)
}

func TestMCPMaintenanceConcurrentPartialChanges(t *testing.T) {
	o := newMCPOwner(t)
	item := o.item("Concurrent maintenance fixture", uuid.Nil)
	id := o.create("items_maintenance_create", map[string]any{"id": item, "name": "Scheduled service", dayKey: "2026-03-16"})
	start := make(chan struct{})
	results := make(chan string, 2)
	for _, fields := range []map[string]any{{"id": id, "name": "Renamed service"}, {"id": id, "cost": 125}} {
		go func() {
			<-start
			result := mcpPost(o.r, o.token, map[string]any{
				keyJSONRPC: "2.0", "id": 1, keyMethod: mcpToolsCall,
				mcpParamsKey: map[string]any{"name": maintenanceUpdate, mcpArgumentsKey: fields},
			})
			results <- result.Body.String()
		}()
	}
	close(start)
	for range 2 {
		require.NotContains(t, <-results, `"isError":true`)
	}
	var maintenance struct {
		Entries []repo.MaintenanceEntryWithDetails
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok(maintenanceQuery, nil)), &maintenance))
	require.Len(t, maintenance.Entries, 1)
	require.Equal(t, "Renamed service", maintenance.Entries[0].Name)
	require.InDelta(t, 125, maintenance.Entries[0].Cost, 0.001)
}

func TestMaintenanceEstimateAndActualSpend(t *testing.T) {
	o := newContactOwner(t)
	const (
		estimatedCost = "estimatedCost"
		actualCost    = "actualCost"
		legacyCost    = "cost"
		scheduled     = "2026-02-08"
		completed     = "2026-02-09"
	)
	item := o.item("Fixtures with planned and paid maintenance", uuid.Nil)
	root := "/api/v1/entities/" + item.String() + "/maintenance"
	create := func(body map[string]any) uuid.UUID {
		t.Helper()
		created := appointmentRequest(t, o, http.MethodPost, root, o.gid, body)
		require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
		var entry repo.MaintenanceEntry
		require.NoError(t, json.Unmarshal(created.Body.Bytes(), &entry))
		return entry.ID
	}
	planned := create(map[string]any{
		"name": "Replacement estimate", dayKey: scheduled, estimatedCost: 50, legacyCost: "0",
	})
	paid := o.create("items_maintenance_create", map[string]any{
		"id": item, "name": "Paid repair", keyCompletedDate: completed, actualCost: 75,
	})
	legacyPlanned := create(map[string]any{"name": "Legacy estimate", dayKey: scheduled, legacyCost: "12"})
	legacyPaid := create(map[string]any{"name": "Legacy completed", keyCompletedDate: completed, legacyCost: "20"})

	list := func() map[uuid.UUID]repo.MaintenanceEntryWithDetails {
		t.Helper()
		result := appointmentRequest(t, o, http.MethodGet, root, o.gid, nil)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		var rows []repo.MaintenanceEntryWithDetails
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &rows))
		entries := make(map[uuid.UUID]repo.MaintenanceEntryWithDetails, len(rows))
		for _, row := range rows {
			entries[row.ID] = row
		}
		return entries
	}
	entries := list()
	require.InDelta(t, 50, *entries[planned].EstimatedCost, 0.001)
	require.False(t, entries[planned].CountsAsSpend)
	require.True(t, entries[paid].CountsAsSpend)
	require.InDelta(t, 75, *entries[paid].SpendAmount, 0.001)
	require.InDelta(t, 20, *entries[legacyPaid].SpendAmount, 0.001)
	require.False(t, entries[legacyPlanned].CountsAsSpend)
	require.InDelta(t, 12, entries[legacyPlanned].Cost, 0.001)

	completeURL := "/api/v1/maintenance/" + planned.String() + "/complete"
	complete := appointmentRequest(t, o, http.MethodPost, completeURL, o.gid, map[string]any{keyCompletedDate: completed})
	require.Equal(t, http.StatusOK, complete.Code, complete.Body.String())
	conflict := appointmentRequest(t, o, http.MethodPost, completeURL, o.gid, map[string]any{keyCompletedDate: scheduled})
	require.Equal(t, http.StatusConflict, conflict.Code, conflict.Body.String())
	o.fails(maintenanceComplete, map[string]any{"id": planned, keyCompletedDate: scheduled}, "conflict")
	oldSave := appointmentRequest(t, o, http.MethodPut, "/api/v1/maintenance/"+legacyPlanned.String(), o.gid,
		map[string]any{"name": "Legacy estimate", dayKey: scheduled, keyCompletedDate: completed, legacyCost: "12"})
	require.Equal(t, http.StatusOK, oldSave.Code, oldSave.Body.String())
	notesOnly := appointmentRequest(t, o, http.MethodPut, "/api/v1/maintenance/"+legacyPaid.String(), o.gid,
		map[string]any{"name": "Legacy completed", keyCompletedDate: completed, legacyCost: "20", keyDescription: "Notes only"})
	require.Equal(t, http.StatusOK, notesOnly.Code, notesOnly.Body.String())

	estimateOnly := appointmentRequest(t, o, http.MethodPut, "/api/v1/maintenance/"+legacyPaid.String(), o.gid,
		map[string]any{"name": "Legacy completed", keyCompletedDate: completed, estimatedCost: 50})
	require.Equal(t, http.StatusOK, estimateOnly.Code, estimateOnly.Body.String())
	entries = list()
	require.Equal(t, completed, entries[planned].CompletedDate.String())
	require.InDelta(t, 50, *entries[planned].EstimatedCost, 0.001)
	require.False(t, entries[planned].CountsAsSpend)
	require.False(t, entries[legacyPlanned].CountsAsSpend)
	require.InDelta(t, 20, *entries[legacyPaid].SpendAmount, 0.001)

	require.InDelta(t, 50, *entries[legacyPaid].EstimatedCost, 0.001)
	explicitZero := appointmentRequest(t, o, http.MethodPut, "/api/v1/maintenance/"+legacyPlanned.String(), o.gid,
		map[string]any{"name": "Legacy estimate", dayKey: scheduled, keyCompletedDate: completed, legacyCost: "0"})
	require.Equal(t, http.StatusOK, explicitZero.Code, explicitZero.Body.String())
	require.Zero(t, list()[legacyPlanned].Cost)

	o.ok(maintenanceUpdate, map[string]any{"id": planned, actualCost: 0})
	zero := list()[planned]
	require.True(t, zero.CountsAsSpend)
	require.NotNil(t, zero.ActualCost)
	require.Zero(t, *zero.SpendAmount)

	o.ok(maintenanceUpdate, map[string]any{"id": legacyPaid, actualCost: 0})
	o.ok(maintenanceUpdate, map[string]any{"id": legacyPaid, actualCost: nil})
	cleared := list()[legacyPaid]
	require.InDelta(t, 20, cleared.Cost, 0.001)
	require.False(t, cleared.LegacyCostEligible)
	require.False(t, cleared.CountsAsSpend)

	concurrent := create(map[string]any{"name": "Concurrent completion", dayKey: scheduled, estimatedCost: 15})
	start := make(chan struct{})
	type winner struct {
		day     string
		changed bool
	}
	done := make(chan winner, 2)
	completeRequest := httptest.NewRequest(http.MethodPost, "/api/v1/maintenance/"+concurrent.String()+"/complete",
		strings.NewReader(`{"completedDate":"`+completed+`"}`))
	completeRequest.Header.Set("Content-Type", "application/json")
	completeRequest.Header.Set("Authorization", "Bearer "+o.token)
	completeRequest.Header.Set("X-Tenant", o.gid.String())
	go func() {
		<-start
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, completeRequest)
		if res.Code != http.StatusOK {
			assert.Equal(t, http.StatusConflict, res.Code, res.Body.String())
		}
		done <- winner{completed, res.Code == http.StatusOK}
	}()
	go func() {
		<-start
		result, failed := o.callAs(o.token, maintenanceComplete, map[string]any{"id": concurrent, keyCompletedDate: scheduled})
		if failed {
			assert.Contains(t, result, "conflict")
		}
		done <- winner{scheduled, !failed}
	}()
	close(start)
	first, second := <-done, <-done
	require.NotEqual(t, first.changed, second.changed)
	winningDay := first.day
	if second.changed {
		winningDay = second.day
	}
	persisted := list()[concurrent]
	require.Equal(t, winningDay, persisted.CompletedDate.String())
	require.False(t, persisted.CountsAsSpend)
}
