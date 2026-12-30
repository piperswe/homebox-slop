package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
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
	require.NoError(t, o.a.db.Entity.UpdateOneID(estimated).SetEstimatedMarketValue(100.004).SetPurchasePrice(5).Exec(repo.FixtureCtx(ctx)))
	for _, name := range []string{"Priced", "Priced too"} {
		require.NoError(t, o.a.db.Entity.UpdateOneID(o.item(name, room)).SetPurchasePrice(1.004).Exec(repo.FixtureCtx(ctx)))
	}
	legacy := o.item("Legacy sale sentinel", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(legacy).SetPurchasePrice(1100).
		SetSoldDate(time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC)).Exec(repo.FixtureCtx(ctx)))
	bike := o.item("Sold bike", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(bike).SetPurchasePrice(1100).
		SetSoldDate(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(repo.FixtureCtx(ctx)))
	require.NoError(t, o.a.db.Entity.UpdateOneID(o.item("Gift", room)).SetPurchasePrice(70).
		SetGarageDispositionKind("gift").SetGarageDispositionPrecision("unknown").Exec(repo.FixtureCtx(ctx)))
	require.NoError(t, o.a.db.Entity.UpdateOneID(o.item("Archived", room)).SetPurchasePrice(900).SetArchived(true).Exec(repo.FixtureCtx(ctx)))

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
	itemType := o.entity(bike).EntityType.ID.String()
	for _, broken := range []string{"gone", itemType[:34] + "zz", "zz" + itemType[2:], "x" + itemType + "y"} {
		o.get("/entities?entityTypeIds="+broken, &listed)
		require.Empty(t, listed.Items, "%s is no type and must not widen the search", broken)
	}
	for _, spelling := range []string{strings.ToUpper(itemType), strings.ReplaceAll(itemType, "-", ""), "urn:uuid:" + itemType} {
		o.get("/entities?isLocation=true&entityTypeIds="+spelling, &listed)
		require.NotEmpty(t, listed.Items, spelling)
		require.Nil(t, listed.Items[0].ContainedItemCount, "an item is not a place, whatever the list was asked for")
	}

	// A location that was once an item keeps its price, which no total counts.
	shelf := o.location("Shelf that was an item", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(shelf).SetPurchasePrice(500).Exec(repo.FixtureCtx(ctx)))
	mixed := repo.EntityListResult{}
	o.get("/entities?entityTypeIds="+o.entity(shelf).EntityType.ID.String()+"&entityTypeIds="+itemType, &mixed)
	require.Contains(t, lo.Map(mixed.Items, func(e repo.EntitySummary, _ int) uuid.UUID { return e.ID }), shelf)
	require.InDelta(t, want, mixed.TotalPrice, 1e-9)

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

// Old data can have an item between two locations, more items inside each other
// than are followed, and sums below a cent.
func TestMCPValuationPlacementAndPrecision(t *testing.T) {
	o := newContactOwner(t)
	ctx := t.Context()
	room := o.location("Rollup room", uuid.Nil)
	drawer := o.location("Rollup drawer", uuid.Nil)
	box := o.item("Rollup box", room)
	require.NoError(t, o.a.db.Entity.UpdateOneID(drawer).SetParentID(box).Exec(repo.FixtureCtx(ctx)))
	cable := o.item("Rollup cable", drawer)
	require.NoError(t, o.a.db.Entity.UpdateOneID(cable).SetPurchasePrice(0.00000001).SetEstimatedMarketValue(0.00000002).Exec(repo.FixtureCtx(ctx)))

	type bucket struct {
		Label            string  `json:"label"`
		ItemCount        int     `json:"itemCount"`
		PurchaseTotal    float64 `json:"purchaseTotal"`
		MarketValueTotal float64 `json:"marketValueTotal"`
		ValueTotal       float64 `json:"valueTotal"`
	}
	valuation := func() map[string]bucket {
		var out struct {
			Totals     bucket   `json:"totals"`
			ByLocation []bucket `json:"byLocation"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", nil)), &out))
		got := map[string]bucket{"": out.Totals}
		for _, b := range out.ByLocation {
			got[b.Label] = b
		}
		return got
	}
	got := valuation()
	for label, count := range map[string]int{"": 2, "Rollup room": 2, "Rollup drawer": 1} {
		require.Equal(t, bucket{Label: got[label].Label, ItemCount: count, PurchaseTotal: 0.00000001, MarketValueTotal: 0.00000002, ValueTotal: 0.00000002}, got[label], label)
	}

	// The last item that is still in the room, and the first that is not.
	parent := room
	var chain []uuid.UUID
	for range 65 {
		id := o.a.db.Entity.Create().SetName("Nested").SetGroupID(o.gid).SetEntityTypeID(o.entity(box).EntityType.ID).
			SetParentID(parent).SaveX(repo.FixtureCtx(ctx)).ID
		chain, parent = append(chain, id), id
	}
	require.Equal(t, room, locationOf(o.entity(chain[63])))
	require.Equal(t, uuid.Nil, locationOf(o.entity(chain[64])))
	require.Equal(t, 2+64, valuation()["Rollup room"].ItemCount)
	var listed repo.EntityListResult
	o.get("/entities?isLocation=true", &listed)
	for _, l := range listed.Items {
		if l.ID == room {
			require.Equal(t, 2+64, *l.ContainedItemCount)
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

// A total of 0 comes with whether anything in it has a known value, so that a
// page can show "not known" and $0.00 apart.
func TestTotalsSayWhetherTheyAreKnown(t *testing.T) {
	o := newContactOwner(t)
	price := func(id uuid.UUID, amount float64) {
		require.NoError(t, o.a.db.Entity.UpdateOneID(id).SetPurchasePrice(amount).SetGaragePurchasePriceKnown(true).Exec(repo.FixtureCtx(t.Context())))
	}
	check := func(location uuid.UUID, items, valued int, want float64) {
		t.Helper()
		var out repo.EntityOut
		o.get("/entities/"+location.String(), &out)
		require.InDelta(t, want, *out.TotalPrice, 1e-9)
		require.Equal(t, valued > 0, *out.TotalPriceKnown)
		var listed repo.EntityListResult
		o.get("/entities?parentIds="+location.String(), &listed)
		require.InDelta(t, want, listed.TotalPrice, 1e-9)
		require.Equal(t, valued > 0, listed.TotalPriceKnown)
		var home repo.GroupStatistics
		o.get("/groups/statistics", &home)
		require.Equal(t, []int{items, valued}, []int{home.TotalItems, home.ValuedItems})
		var coverage repo.CoverageReport
		o.get("/coverage", &coverage)
		require.Equal(t, valued, lo.CountBy(coverage.Items, func(i repo.CoverageItem) bool { return i.ValueKnown }))
	}

	room := o.location("Room", uuid.Nil)
	check(room, 0, 0, 0)
	free := o.item("Free", room)
	other := o.item("No price", room)
	check(room, 2, 0, 0)
	require.False(t, o.entity(free).PurchasePriceKnown)
	price(free, 0)
	check(room, 2, 1, 0)
	require.True(t, o.entity(free).PurchasePriceKnown)
	price(other, 12.5)
	check(room, 2, 2, 12.5)
}
