package services

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestEnrichmentEstimateLimits(t *testing.T) {
	for _, tc := range []struct {
		name                                       string
		daily, monthly, spentDay, spentMonth, want int64
		unpriced, unlimited                        bool
		blocked                                    string
	}{
		{name: "unlimited", unpriced: true, unlimited: true},
		{name: "day", daily: 25, monthly: 100, spentDay: 25, spentMonth: 40, blocked: "ceiling:day"},
		{name: "month exhausted", daily: 25, monthly: 100, spentDay: 10, spentMonth: 100, blocked: "ceiling:month"},
		{name: "month remaining", daily: 25, monthly: 100, spentDay: 10, spentMonth: 90, want: 10},
		{name: "missing price", daily: 25, unpriced: true, want: 25, blocked: "unpriced"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := Estimate{Items: 10}
			if tc.unpriced {
				e.Unpriced = []spec.Stage{spec.StageIdentify}
			}
			e.limits(repo.EnrichSettings{DailyMicros: tc.daily, MonthlyMicros: tc.monthly}, tc.spentDay, tc.spentMonth, false)
			require.Equal(t, tc.want, e.CeilingMicros)
			require.Equal(t, tc.unlimited, e.Unlimited)
			require.Equal(t, tc.blocked, e.Blocked)
		})
	}
}
