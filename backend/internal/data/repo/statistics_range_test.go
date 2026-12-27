package repo

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPurchasePriceRangeDefaultsClampPreviousMonth(t *testing.T) {
	for _, tc := range []struct {
		now  string
		want string
	}{
		{"2026-03-31T12:30:45.123Z", "2026-02-28T12:30:45.123Z"},
		{"2024-03-31T12:30:45.123Z", "2024-02-29T12:30:45.123Z"},
		{"2026-05-31T08:00:00-06:00", "2026-04-30T08:00:00-06:00"},
		{"2026-10-31T12:30:00Z", "2026-09-30T12:30:00Z"},
		{"2026-01-31T08:00:00Z", "2025-12-31T08:00:00Z"},
		{"2026-04-15T08:00:00Z", "2026-03-15T08:00:00Z"},
	} {
		t.Run(tc.now, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339Nano, tc.now)
			require.NoError(t, err)
			start, end, err := PurchasePriceRange("", "", now, false)
			require.NoError(t, err)
			require.Equal(t, tc.want, start.Format(time.RFC3339Nano))
			require.True(t, now.Equal(end))
		})
	}
}

func TestPurchasePriceRangeBounds(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	start, end, err := PurchasePriceRange("2026-03-31", "2026-03-31", now, false)
	require.NoError(t, err)
	require.Equal(t, "2026-03-31T00:00:00Z", start.Format(time.RFC3339))
	require.Equal(t, "2026-04-01T00:00:00Z", end.Format(time.RFC3339))
	start, end, err = PurchasePriceRange("", "2026-03-31T12:00:00-06:00", now, true)
	require.NoError(t, err)
	require.Equal(t, "2026-02-28T12:00:00-06:00", start.Format(time.RFC3339))
	require.Equal(t, "2026-03-31T12:00:00-06:00", end.Format(time.RFC3339))
	// Equal explicitly timed bounds retain the existing empty-range behavior.
	start, end, err = PurchasePriceRange("2026-03-31T12:00:00Z", "2026-03-31T12:00:00Z", now, true)
	require.NoError(t, err)
	require.True(t, start.Equal(end))
	_, _, err = PurchasePriceRange("", "2026-03-31T12:00:00-06:00", now, false)
	require.Error(t, err, "REST continues to accept date-only parameters")
	for _, tc := range [][2]string{
		{"2026-04-01", "2026-03-31"},
		{"2026-04-02", "2026-03-31"},
		{"no", "2026-03-31"},
		{"", "2026-02-30"},
		{"", "9999-12-31"},
	} {
		_, _, err := PurchasePriceRange(tc[0], tc[1], now, false)
		require.Error(t, err)
	}
}
