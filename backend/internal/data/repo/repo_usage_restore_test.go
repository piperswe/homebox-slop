package repo

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestRestoreTripAuditClockMatchesLiveReadings(t *testing.T) {
	for _, test := range []struct {
		name, start, finish string
		valid               bool
	}{
		{name: "only start time", start: "11:00", valid: true},
		{name: "only finish time", finish: "14:00", valid: true},
		{name: "both in order", start: "11:00", finish: "14:00", valid: true},
		{name: "clock runs backward", start: "14:00", finish: "11:00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			observation := garage.UsageObservation{
				RawValue: "5",
				Unit:     "km",
				At:       garage.UsagePoint{Date: "2026-01-10", Order: 2, Time: test.finish},
				TripStart: &garage.UsagePoint{
					Date: "2026-01-10", Order: 1, Time: test.start,
				},
			}
			err := validateUsageAuditObservation(observation, garage.Distance, garage.Trips)
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errUsageStoredHistory)
			}
		})
	}
}

func TestRestoreAnnualUsageAcceptsOnlyQuantitiesFromSupportedUnits(t *testing.T) {
	require.True(t, validRestoredAnnualUsage("1/60", garage.Duration))
	require.True(t, validRestoredAnnualUsage("25146/15625", garage.Distance))
	require.True(t, validRestoredAnnualUsage("2", garage.Cycles))
	require.False(t, validRestoredAnnualUsage("1/7", garage.Duration))
	require.False(t, validRestoredAnnualUsage("1/2", garage.Cycles))
	require.False(t, validRestoredAnnualUsage("1e999999", garage.Distance))
	require.False(t, validRestoredUsageAuditJSON(strings.Repeat("x", 16385)))
}
