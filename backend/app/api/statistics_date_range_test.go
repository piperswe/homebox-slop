package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestStatisticsPurchasePriceCalendarDateRanges(t *testing.T) {
	o := newMCPOwner(t)
	loc := o.location("Statistics fixture", uuid.Nil)
	const day = "2026-03-31"
	start := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	for _, fixture := range []struct {
		name  string
		at    time.Time
		price float64
	}{
		{"Before range", start.Add(-time.Hour), 10},
		{"At start", start, 20},
		{"Within end day", end.Add(-time.Hour), 30},
		{"At exclusive boundary", end, 40},
	} {
		id := o.item(fixture.name, loc)
		_, err := o.a.db.Sql().ExecContext(t.Context(), "UPDATE entities SET created_at=$1, purchase_price=$2 WHERE id=$3", fixture.at, fixture.price, id)
		require.NoError(t, err)
	}
	readREST := func(query string) repo.ValueOverTime {
		t.Helper()
		rec := o.rest(http.MethodGet, "/groups/statistics/purchase-price?"+query, o.token, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var stats repo.ValueOverTime
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stats))
		return stats
	}
	checkDay := func(t *testing.T, stats repo.ValueOverTime) {
		t.Helper()
		require.True(t, start.Equal(stats.Start))
		require.True(t, end.Equal(stats.End))
		require.InDelta(t, 10.0, stats.PriceAtStart, 1e-9)
		require.InDelta(t, 60.0, stats.PriceAtEnd, 1e-9)
		require.Len(t, stats.Entries, 2)
		require.Equal(t, "At start", stats.Entries[0].Name)
		require.Equal(t, "Within end day", stats.Entries[1].Name)
	}
	t.Run("inclusive REST end day", func(t *testing.T) {
		checkDay(t, readREST("start="+day+"&end="+day))
	})
	t.Run("inclusive MCP end day", func(t *testing.T) {
		var stats repo.ValueOverTime
		require.NoError(t, json.Unmarshal([]byte(o.ok("group_statistics_purchase_price", map[string]any{"start": day, "end": day})), &stats))
		checkDay(t, stats)
	})
	t.Run("historical end anchored to prior calendar month", func(t *testing.T) {
		stats := readREST("end=" + day)
		require.Equal(t, "2026-02-28", stats.Start.Format(time.DateOnly))
		require.True(t, end.Equal(stats.End))
		require.InDelta(t, 60.0, stats.PriceAtEnd, 1e-9)
		var mcp repo.ValueOverTime
		require.NoError(t, json.Unmarshal([]byte(o.ok("group_statistics_purchase_price", map[string]any{"end": day})), &mcp))
		require.Equal(t, stats, mcp)
		leap := readREST("end=2024-03-31")
		require.Equal(t, "2024-02-29", leap.Start.Format(time.DateOnly))
	})
	t.Run("reversed and malformed ranges rejected", func(t *testing.T) {
		for _, query := range []string{"start=2026-04-01&end=" + day, "start=2026-05-01&end=" + day, "end=2026-02-30"} {
			rec := o.rest(http.MethodGet, "/groups/statistics/purchase-price?"+query, o.token, nil)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		}
		o.fails("group_statistics_purchase_price", map[string]any{"start": "2026-04-01", "end": day}, "start")
	})
	t.Run("MCP timestamps retain exact exclusive bound", func(t *testing.T) {
		var stats repo.ValueOverTime
		require.NoError(t, json.Unmarshal([]byte(o.ok("group_statistics_purchase_price", map[string]any{"start": day, "end": "2026-03-31T23:00:00Z"})), &stats))
		require.True(t, end.Add(-time.Hour).Equal(stats.End))
		require.Len(t, stats.Entries, 1)
		require.InDelta(t, 30.0, stats.PriceAtEnd, 1e-9)
	})
}
