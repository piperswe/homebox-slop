package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (o *mcpOwner) get(path string, out any) {
	o.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
	req.Header.Set("Authorization", "Bearer "+o.token)
	rec := httptest.NewRecorder()
	o.r.ServeHTTP(rec, req)
	require.Equal(o.t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), out))
}

// The figures the pages show and the ones MCP reports, as served.
func TestTotalsAgreeAcrossEndpoints(t *testing.T) {
	o := newContactOwner(t)
	ctx := t.Context()
	room := o.location("Totals room", uuid.Nil)
	estimated := o.item("Estimated", room)
	// Fractions of a cent, as a currency with three decimals has.
	require.NoError(t, o.a.db.Entity.UpdateOneID(estimated).SetEstimatedMarketValue(100.004).SetPurchasePrice(5).Exec(ctx))
	for _, name := range []string{"Priced", "Priced too"} {
		require.NoError(t, o.a.db.Entity.UpdateOneID(o.item(name, room)).SetPurchasePrice(1.004).Exec(ctx))
	}
	legacy := o.item("Legacy sale sentinel", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(legacy).SetPurchasePrice(1100).
		SetSoldDate(time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC)).Exec(ctx))
	bike := o.item("Sold bike", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(bike).SetPurchasePrice(1100).
		SetSoldDate(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(ctx))
	require.NoError(t, o.a.db.Entity.UpdateOneID(o.item("Gift", room)).SetPurchasePrice(70).
		SetGarageDispositionKind("gift").SetGarageDispositionPrecision("unknown").Exec(ctx))
	require.NoError(t, o.a.db.Entity.UpdateOneID(o.item("Archived", room)).SetPurchasePrice(900).SetArchived(true).Exec(ctx))

	const want, count = 100.004 + 2*1.004 + 1100, 4

	var home repo.GroupStatistics
	o.get("/groups/statistics", &home)
	require.Equal(t, count, home.TotalItems)
	require.InDelta(t, want, home.TotalItemPrice, 1e-9)

	var value repo.ValueReport
	o.get("/value", &value)
	require.Len(t, value.Items, count)
	require.InDelta(t, want, repo.Totals(value.Items).Total, 1e-9)

	var coverage repo.CoverageReport
	o.get("/coverage", &coverage)
	require.Len(t, coverage.Items, count)
	var insurance float64
	for _, item := range coverage.Items {
		insurance += item.Value
	}
	require.InDelta(t, want, insurance, 1e-9)

	var location repo.EntityOut
	o.get("/entities/"+room.String(), &location)
	require.InDelta(t, want, *location.TotalPrice, 1e-9)
	var listed repo.EntityListResult
	o.get("/entities?parentIds="+room.String(), &listed)
	require.Len(t, listed.Items, count+2, "sold items stay in the list")
	require.InDelta(t, *location.TotalPrice, listed.TotalPrice, 1e-12)
	var locations repo.EntityListResult
	o.get("/entities?isLocation=true", &locations)
	for _, l := range locations.Items {
		if l.ID == room {
			require.Equal(t, count, *l.ContainedItemCount)
		}
	}

	type totals struct {
		ItemCount  int     `json:"itemCount"`
		ValueTotal float64 `json:"valueTotal"`
	}
	var summary struct {
		Totals     totals   `json:"totals"`
		ByLocation []totals `json:"byLocation"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", nil)), &summary))
	require.Equal(t, count, summary.Totals.ItemCount)
	require.InDelta(t, want, summary.Totals.ValueTotal, 1e-9)
	require.Len(t, summary.ByLocation, 1)
	require.InDelta(t, want, summary.ByLocation[0].ValueTotal, 1e-9)
	require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", map[string]any{"excludeSold": false})), &summary))
	require.Equal(t, count+2, summary.Totals.ItemCount)
	require.InDelta(t, want+1100+70, summary.Totals.ValueTotal, 1e-9)

	for _, args := range []map[string]any{{}, {"includeMetadata": true}} {
		var tree []struct {
			ID    uuid.UUID `json:"id"`
			Count *int      `json:"containedItemCount"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("locations_tree", args)), &tree))
		for _, node := range tree {
			require.NotNil(t, node.Count)
			if node.ID == room {
				require.Equal(t, count, *node.Count)
			}
		}
	}
}

func TestMCPTagVehicleFlag(t *testing.T) {
	o := newMCPOwner(t)
	flag := func(id uuid.UUID) bool {
		t.Helper()
		var out repo.TagOut
		require.NoError(t, json.Unmarshal([]byte(o.ok("tags_get", map[string]any{"id": id})), &out))
		return out.IsVehicle
	}
	boats := o.create("tags_create", map[string]any{"name": "Boats", "isVehicle": true})
	require.True(t, flag(boats))
	require.False(t, flag(o.create("tags_create", map[string]any{"name": "Tools"})))
	o.ok("tags_update", map[string]any{"id": boats, "name": "Boats and trailers"})
	require.True(t, flag(boats), "an update that does not mention it leaves it alone")
	o.ok("tags_update", map[string]any{"id": boats, "isVehicle": false})
	require.False(t, flag(boats))
}
