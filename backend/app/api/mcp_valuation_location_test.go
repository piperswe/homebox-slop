package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const testMCPValuationLocationIDs = "locationIds"

func TestMCPValuationFollowsResolvedLocation(t *testing.T) {
	o := newMCPOwner(t)
	garage := o.location("Valuation Garage", uuid.Nil)
	attic := o.location("Valuation Attic", uuid.Nil)
	box := o.item("Valuation Box", garage)
	inner := o.create("items_create", map[string]any{
		"name": "Valuation Inner", keyParentID: box, keyLocationID: attic,
	})
	_ = o.create("items_create", map[string]any{
		"name": "Valuation Cable", keyParentID: inner, "purchasePrice": 25,
	})
	for _, tc := range []struct {
		args map[string]any
		want float64
	}{
		{map[string]any{"excludeLocationIds": []uuid.UUID{garage}}, 0},
		{map[string]any{"excludeLocationIds": []uuid.UUID{attic}}, 25},
		{map[string]any{testMCPValuationLocationIDs: []uuid.UUID{garage}}, 25},
		{map[string]any{testMCPValuationLocationIDs: []uuid.UUID{attic}}, 0},
	} {
		var out struct {
			Totals struct {
				PurchaseTotal float64 `json:"purchaseTotal"`
			} `json:"totals"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", tc.args)), &out))
		require.InDelta(t, tc.want, out.Totals.PurchaseTotal, 0)
	}
}

func TestMCPInventoryQueryCalendarBoundsAndResolvedPlacement(t *testing.T) {
	o := newMCPOwner(t)
	root := o.location("Inventory root fixture", uuid.Nil)
	nested := o.location("Inventory nested fixture", root)
	box := o.item("Inventory box fixture", nested)
	child := o.item("Inventory child fixture", box)
	early := o.item("Inventory date fixture early", uuid.Nil)
	exact := o.item("Inventory date fixture exact", uuid.Nil)
	later := o.item("Inventory date fixture later", uuid.Nil)
	following := o.item("Inventory date fixture tomorrow", uuid.Nil)
	ctx := t.Context()
	day := time.Date(2025, 5, 13, 0, 0, 0, 0, time.UTC)
	exactTime := day.Add(16 * time.Hour)
	for id, at := range map[uuid.UUID]time.Time{early: day, exact: exactTime, later: exactTime.Add(time.Nanosecond), following: day.AddDate(0, 0, 1)} {
		require.NoError(t, o.a.db.Entity.UpdateOneID(id).SetUpdatedAt(at).Exec(repo.FixtureCtx(ctx)))
	}
	query := func(args map[string]any) []map[string]any {
		t.Helper()
		var out struct{ Items []map[string]any }
		require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", args)), &out))
		return out.Items
	}
	ids := func(rows []map[string]any) []any {
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			out = append(out, row["id"])
		}
		return out
	}
	bounds := map[string]any{"q": "Inventory date fixture", "updatedAfter": "2025-05-13", "updatedBefore": "2025-05-13"}
	require.ElementsMatch(t, []any{early.String(), exact.String(), later.String()}, ids(query(bounds)))
	bounds["updatedBefore"] = "2025-05-13T12:00:00-04:00"
	require.ElementsMatch(t, []any{early.String(), exact.String()}, ids(query(bounds)))
	bounds["updatedBefore"] = "2025-05-13T16:00:00"
	require.ElementsMatch(t, []any{early.String(), exact.String()}, ids(query(bounds)))
	bounds["updatedBefore"] = "2025-05-32"
	o.fails("inventory_query", bounds, "updatedBefore")

	output := query(map[string]any{"q": "Inventory", "view": "full", "selectFields": []string{"id", keyLocationID, providerLocationKey, "locationName", "locationPath"}})
	byID := make(map[string]map[string]any, len(output))
	for _, row := range output {
		byID[row["id"].(string)] = row
	}
	for id, want := range map[uuid.UUID]uuid.UUID{root: root, nested: nested, box: nested, child: nested} {
		row := byID[id.String()]
		require.Equal(t, want.String(), row[keyLocationID])
		require.Equal(t, row[keyLocationID], row[providerLocationKey].(map[string]any)["id"])
		require.Equal(t, row["locationName"], row[providerLocationKey].(map[string]any)["name"])
	}
	require.Equal(t, "Inventory root fixture / Inventory nested fixture", byID[child.String()]["locationPath"])
	require.NotContains(t, byID[early.String()], providerLocationKey)
	require.NotContains(t, byID[early.String()], keyLocationID)
	missing := query(map[string]any{"q": "Inventory", "missingFields": []string{providerLocationKey}})
	require.ElementsMatch(t, []any{early.String(), exact.String(), later.String(), following.String()}, ids(missing))
}

func TestMCPInventoryValuationAgeMatchesExplicitUTCDate(t *testing.T) {
	o := newMCPOwner(t)
	boundary := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -30)
	older := o.item("Inventory valuation age older", uuid.Nil)
	atCutoff := o.item("Inventory valuation age cutoff", uuid.Nil)
	for id, date := range map[uuid.UUID]time.Time{older: boundary.AddDate(0, 0, -1), atCutoff: boundary} {
		require.NoError(t, o.a.db.Entity.UpdateOneID(id).SetEstimatedMarketValue(10).SetEstimatedMarketValueDate(date).Exec(repo.FixtureCtx(t.Context())))
	}
	for key, input := range map[string]any{"maxValuationAgeDays": 30, "staleBefore": boundary.Format(time.DateOnly)} {
		var result struct{ Items []struct{ ID uuid.UUID } }
		require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{
			"q": "Inventory valuation age", "valuationStatus": "stale", key: input,
		})), &result))
		require.Len(t, result.Items, 1)
		require.Equal(t, older, result.Items[0].ID)
	}
}
