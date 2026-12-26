package garage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWheelTermWindowUsesConfirmedIntervals(t *testing.T) {
	tire, host, meterID := uuid.New(), uuid.New(), uuid.New()
	before := mountRecord(mountPoint("01", "", 1), "10000", "mi")
	rotation := mountRecord(mountPoint("05", "", 2), "13000", "mi")
	later := mountRecord(mountPoint("10", "", 1), "14000", "mi")
	last := mountRecord(mountPoint("13", "", 1), "15000", "mi")
	firstFit, rotateAt := mountPoint("01", "", 100), mountPoint("05", "", 100)
	mounts := []Installation{
		{ID: uuid.New(), PartID: tire, HostID: host, Start: firstFit, End: &rotateAt,
			StartReadings: map[uuid.UUID]uuid.UUID{meterID: before.ID}, EndReadings: map[uuid.UUID]uuid.UUID{meterID: rotation.ID}, Revision: 1},
		{ID: uuid.New(), PartID: tire, HostID: host, Start: rotateAt,
			StartReadings: map[uuid.UUID]uuid.UUID{meterID: rotation.ID}, Revision: 1},
	}
	meters := map[uuid.UUID]MountMeter{host: mountMeter(t, meterID, Distance, Counter, before, rotation, later, last)}
	through := mountPoint("13", "12:00", 1_000_000)
	for _, tc := range []struct {
		name   string
		from   UsagePoint
		known  string
		gap    MountedUsageGap
		latest string
	}{
		{"linked fit boundary", rotateAt, "2000", 0, last.At.Date},
		{"straddled cutoff", mountPoint("06", "", 1), "1000", MountMissingFirstReading, last.At.Date},
		{"unrelated same-day order", mountPoint("10", "", 1), "", MountMissingFirstReading | MountMissingLastReading, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			use := CalculateMountedUsageWithOptions(tire, mounts, meters, through, MountedUsageOptions{Dimension: Distance, From: &tc.from})
			if tc.known == "" {
				require.Empty(t, use.Known)
			} else {
				want, err := NormalizeQuantity(tc.known, "mi", Distance)
				require.NoError(t, err)
				require.Equal(t, want, use.Known)
			}
			require.Equal(t, tc.gap, use.Gaps)
			require.Equal(t, tc.latest, use.MeasuredThrough)
		})
	}
}
