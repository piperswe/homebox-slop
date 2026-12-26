package garage

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWarrantyStatusBoundariesAndUncertainty(t *testing.T) {
	const today = "2028-02-29"
	for _, tc := range []struct {
		name        string
		expiry      string
		value       string
		complete    bool
		inclusive   bool
		stale       bool
		want        string
		wantReasons []string
	}{
		{"last covered day", today, "160", true, false, false, CoverageActive, nil},
		{"exclusive contract at 100 miles", today, "100584/625", true, false, false, CoverageExpired, []string{"usage_limit"}},
		{"inclusive contract at 100 miles", today, "100584/625", true, true, false, CoverageActive, nil},
		{"measured lower bound above limit", today, "161", false, true, true, CoverageExpired, []string{"usage_limit"}},
		{"missing measurement", today, "", false, true, false, CoverageUncertain, []string{"missing_usage"}},
		{"measured zero in a partial history", today, "0", false, true, false, CoverageUncertain, []string{"usage_gap"}},
		{"stale confirmed measurement", today, "100", true, true, true, CoverageUncertain, []string{"stale_usage"}},
		{"date ended despite usage gap", "2028-02-28", "", false, false, false, CoverageExpired, []string{"date_limit", "missing_usage"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terms := WarrantyTerms{ExpiresOn: tc.expiry, UsageLimit: "100", UsageUnit: "mi",
				UsageMode: UsageRelative, UsageSource: UsageMeter, UsageInclusive: tc.inclusive}
			require.NoError(t, terms.Validate())
			limit, err := NormalizeQuantity("100", "mi", Distance)
			require.NoError(t, err)
			status, err := terms.Status(today, limit, Distance, WarrantyUsage{
				Known: tc.value, Complete: tc.complete, Stale: tc.stale,
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, status.State)
			require.ElementsMatch(t, tc.wantReasons, status.Reasons)
		})
	}
}

func TestWarrantyDurationAndMeasuredBaselines(t *testing.T) {
	terms := WarrantyTerms{StartsOn: "2028-02-29", DurationMonths: 12}
	require.NoError(t, terms.Validate())
	expiry, err := terms.Expiry()
	require.NoError(t, err)
	require.Equal(t, "2029-02-28", expiry)
	terms.ExpiresOn = "2029-02-27"
	expiry, err = terms.Expiry()
	require.NoError(t, err)
	require.Equal(t, "2029-02-27", expiry)
	status, err := (WarrantyTerms{DurationMonths: 12}).Status("2029-03-01", "", "", WarrantyUsage{})
	require.NoError(t, err)
	require.Equal(t, CoverageUncertain, status.State)
	require.Equal(t, []string{"missing_start"}, status.Reasons)

	history := UsageHistory{Samples: []UsageSample{
		{Date: "2028-02-01", Known: "100"},
		{Date: "2028-02-29", Known: "200", Continuity: 1},
	}}
	absolute := WarrantyMeterEvidence(history, -1, UsageAbsolute, "", "2028-02-29")
	require.Equal(t, "200", absolute.Known)
	require.False(t, absolute.Complete)
	require.Equal(t, "2028-02-29", absolute.MeasuredThrough)
	require.Empty(t, WarrantyMeterEvidence(history, -1, UsageAbsolute, "2028-03-01", "2028-03-01").Known)
	require.Empty(t, WarrantyMeterEvidence(UsageHistory{}, -1, UsageAbsolute, "", "2028-02-29").Known)
	require.Empty(t, WarrantyMeterEvidence(history, -1, UsageRelative, "", "2028-02-29").Known)
	require.Empty(t, WarrantyMeterEvidence(history, 0, UsageRelative, "2028-02-02", "2028-02-29").Known)
	got := WarrantyMeterEvidence(history, 0, UsageRelative, "2028-02-01", "2028-02-29")
	require.Equal(t, "100", got.Known)
	require.Equal(t, "2028-02-29", got.MeasuredThrough)
	require.False(t, got.Complete)
}

func TestWarrantyReminderWindow(t *testing.T) {
	const expires = "2028-02-29"
	require.False(t, WarrantyReminderEligible("2028-01-29", expires, 30))
	require.True(t, WarrantyReminderEligible("2028-01-30", expires, 30))
	require.True(t, WarrantyReminderEligible(expires, expires, 30))
	require.False(t, WarrantyReminderEligible("2028-03-01", expires, 30))
	require.False(t, WarrantyReminderEligible(expires, "", 30))
}
