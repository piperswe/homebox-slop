package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	keyDescription      = "description"
	keyCompletedDate    = "completedDate"
	maintenanceQuery    = "maintenance_query"
	maintenanceComplete = "items_maintenance_complete"
)

func TestMCPMaintenanceWorkflow(t *testing.T) {
	o := newMCPOwner(t)
	item := o.item("Filter", o.location("Hall", uuid.Nil))
	create := func() uuid.UUID {
		return o.create("items_maintenance_create", map[string]any{
			"id": item, "name": "Replace", "scheduledDate": "2024-01-03", "cost": 12.5, keyDescription: "Size A",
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
		raw := o.ok(maintenanceQuery, map[string]any{"status": "scheduled", "pageSize": 1, "page": i + 1})
		require.NoError(t, json.Unmarshal([]byte(raw), &result))
		require.Equal(t, 3, result.Total)
		require.Equal(t, i < 2, result.HasMore)
		require.Len(t, result.Entries, 1)
		require.Equal(t, id, result.Entries[0].ID)
		require.Equal(t, item, result.Entries[0].ItemID)
	}
	o.fails(maintenanceQuery, map[string]any{"pageSize": 501}, "pageSize")
	o.fails(maintenanceQuery, map[string]any{"status": "open"}, "status")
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
	require.NotContains(t, o.ok(maintenanceQuery, map[string]any{"status": "completed"}), first.String())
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
	require.NoError(t, json.Unmarshal([]byte(o.ok(maintenanceQuery, map[string]any{"status": "completed"})), &done))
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
		require.Contains(t, list, "vehicles_service_rule_preview")
		require.NotContains(t, list, "vehicles_service_rule_save")
	}
}
