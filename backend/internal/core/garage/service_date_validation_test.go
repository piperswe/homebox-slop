package garage

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceDateAndHistoricalBounds(t *testing.T) {
	require.False(t, ValidServiceDay("0050-01-01"))
	require.False(t, ValidServiceDay("0099-12-31"))
	require.True(t, ValidServiceDay("0100-01-01"))
	const today = "2026-12-25"
	for _, dates := range []HistoricalDate{
		{Precision: "range", DateFrom: "2026-10-01", DateTo: "2027-01-01"},
		{Precision: "month", DateFrom: "2026-12-01", DateTo: "2026-12-31"},
		{Precision: "day", DateFrom: "0050-01-01", DateTo: "0050-01-01"},
	} {
		require.ErrorIs(t, dates.Validate(today), ErrServiceInput)
	}
	require.NoError(t, (HistoricalDate{Precision: "range", DateFrom: "2026-10-01", DateTo: today}).Validate(today))
	require.NoError(t, (HistoricalDate{Precision: "unknown"}).Validate(today))
}
