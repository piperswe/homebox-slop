package garage

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReviewInstallationNestedAssemblyClock(t *testing.T) {
	child, middle, ancestor, host := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	installed := []Installation{
		{ID: uuid.New(), PartID: child, HostID: middle, Start: mountPoint("05", "11:00", 1), Revision: 1},
		{ID: uuid.New(), PartID: middle, HostID: ancestor, Start: mountPoint("05", "", 2), Revision: 1},
		{ID: uuid.New(), PartID: ancestor, HostID: host, Start: mountPoint("05", "10:00", 3), Revision: 1},
	}
	for _, tc := range []struct {
		name     string
		change   func([]Installation)
		conflict bool
	}{
		{"contradictory through undated middle time", func(_ []Installation) {}, true},
		{"same order requires equal known times", func(v []Installation) { v[1].Start.Order = 1; v[2].Start.Order = 1 }, true},
		{"consistent known bounds", func(v []Installation) { v[2].Start.Time = "12:00" }, false},
		{"equal time at different orders", func(v []Installation) { v[2].Start.Time = "11:00" }, false},
		{"unknown ancestor time", func(v []Installation) { v[2].Start.Time = "" }, false},
		{"other day does not bridge clocks", func(v []Installation) { v[1].Start.Date = mountPoint("06", "", 2).Date }, false},
		{"voided middle does not bridge clocks", func(v []Installation) { v[1].Voided = true }, false},
		{"unrelated middle does not bridge clocks", func(v []Installation) { v[1].HostID = uuid.New() }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := slices.Clone(installed)
			tc.change(fixture)
			original := slices.Clone(fixture)
			for range 2 {
				err := ValidateInstallations(fixture, installationToday)
				if tc.conflict {
					require.ErrorIs(t, err, ErrInstallationInput)
				} else {
					require.NoError(t, err)
				}
				slices.Reverse(fixture)
			}
			require.Equal(t, original, fixture, "validation must not invent missing times")
		})
	}
}
