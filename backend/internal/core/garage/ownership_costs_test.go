package garage

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOwnershipLedgerCountsEconomicEventsAndCurrencies(t *testing.T) {
	var ledger CostLedger
	const day = "2024-02-29"
	usd := func(minor int64) *CostAmount { return &CostAmount{Currency: "usd", Exponent: 2, Minor: minor} }
	mixed := CostEvent{CostEventKey: CostEventKey{Source: CostAllocationSource, ID: uuid.New()}, Date: day, DateTo: day,
		Portions: ServiceCostPortions(usd(220_000), []CostPortion{{CostMaintenance, usd(20_000)}, {CostRepair, usd(200_000)}})}
	ledger.Record(mixed)
	ledger.Record(mixed)
	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostExpenseSource, ID: uuid.New()}, Date: day, DateTo: day,
		Credit: true, Portions: []CostPortion{{CostRepair, usd(20_000)}}})
	period := CostPeriod{From: "2024-01-01", To: "2024-12-31"}
	require.Equal(t, []CurrencyTotal{{"usd", "2000.00"}}, ledger.Total(period, "").Amounts)
	require.Equal(t, []CurrencyTotal{{"usd", "200.00"}}, ledger.Total(period, CostMaintenance).Amounts)
	life := ledger.LifecycleCost(period, usd(3_000_000), usd(2_500_000), true)
	require.Equal(t, []CurrencyTotal{{"usd", "7000.00"}}, life.Ownership)
	require.Equal(t, &CurrencyTotal{"usd", "5000.00"}, life.Depreciation)
	require.False(t, life.Partial)
	require.Equal(t, "estimated", ledger.LifecycleCost(period, usd(3_000_000), usd(2_500_000), false).Basis)

	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostVisitSource, ID: uuid.New()}, Date: day, DateTo: day, LegacyOmitted: true,
		Portions: []CostPortion{{CostMaintenance, &CostAmount{Currency: "jpy", Minor: 800}}}})
	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostExpenseSource, ID: uuid.New()}, Date: day, DateTo: day,
		Portions: []CostPortion{{CostFuel, nil}}})
	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostExpenseSource, ID: uuid.New()}, Date: day, DateTo: day,
		Portions: []CostPortion{{CostCharging, &CostAmount{Currency: "cad", Exponent: 2}}}})
	got := ledger.Total(period, "")
	require.Equal(t, []CurrencyTotal{{"cad", "0.00"}, {"jpy", "800"}, {"usd", "2000.00"}}, got.Amounts)
	require.Equal(t, 1, got.MissingAmounts)
	require.Equal(t, 1, got.LegacyOmissions)
	require.True(t, ledger.LifecycleCost(period, usd(3_000_000), usd(2_500_000), true).Partial)
	require.ErrorIs(t, ValidateCurrencyExponent("coin", 9), ErrServiceInput)
}

func TestOwnershipConversionAndComparableUsage(t *testing.T) {
	const day = "2025-06-01"
	a := CostAmount{Currency: "jpy", Minor: 3}
	b := CostAmount{Currency: "usd", Exponent: 2, Minor: 10}
	x := CostAmount{Currency: "jpy", Minor: 1}
	portions := ServiceCostPortions(&a, []CostPortion{{CostRepair, &x}, {CostConsumables, &x}})
	converted := ConvertCostPortions(portions, a, b)
	require.Equal(t, int64(3), converted[0].Amount.Minor)
	require.Equal(t, int64(4), converted[1].Amount.Minor)
	require.Equal(t, int64(3), converted[2].Amount.Minor)
	var ledger CostLedger
	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostVisitSource, ID: uuid.New()}, Date: day, DateTo: day,
		Portions: portions, Converted: converted})
	ledger.Record(CostEvent{CostEventKey: CostEventKey{Source: CostHistorySource, ID: uuid.New()}, Date: day, DateTo: "2025-06-30",
		Portions: []CostPortion{{CostRepair, &b}}})
	yr, err := CostYear(2025)
	require.NoError(t, err)
	require.Equal(t, []CurrencyTotal{{"usd", "0.20"}}, ledger.Total(yr, "").Amounts)
	daily := ledger.Total(CostPeriod{From: day, To: day}, "")
	require.Equal(t, []CurrencyTotal{{"usd", "0.10"}}, daily.Amounts)
	require.Equal(t, 1, daily.DateGaps)
	per, err := OperatingCostPerUnit(daily, "1609344/100000", "mi", Distance)
	require.NoError(t, err)
	require.Empty(t, per)
	daily.DateGaps = 0
	per, err = OperatingCostPerUnit(daily, "1609344/100000", "mi", Distance)
	require.NoError(t, err)
	require.Equal(t, []CurrencyTotal{{"usd", "0.010000"}}, per)
	per, err = OperatingCostPerUnit(daily, "0", "mi", Distance)
	require.NoError(t, err)
	require.Empty(t, per)
}

func TestBuyerHistoryDefaultsToScopedSafeFields(t *testing.T) {
	fileID := uuid.New()
	in := BuyerHistoryInput{Vehicle: BuyerVehicle{Make: "Make with contact", VIN: "secret-vin"},
		Entries: []BuyerHistoryEntry{{Date: "2025-01-01", DateTo: "2025-01-01", Kind: "visit", Title: "Private title",
			Operations: []string{"Oil change"}, Provider: "Private shop", Notes: "<script>Private note</script>", Provenance: "Private source"},
			{Kind: "build", Title: "Secret build"}},
		Files: map[uuid.UUID]BuyerFile{fileID: {Name: "Private receipt", PrintPath: "attachments/file-01.pdf"}}}
	out, err := RedactBuyerHistory(in, BuyerHistorySelection{})
	require.NoError(t, err)
	var html bytes.Buffer
	require.NoError(t, WriteBuyerHistoryHTML(&html, out))
	require.Contains(t, html.String(), "Oil change")
	for _, hidden := range []string{"Make with contact", "secret-vin", "Private", "Secret build", "attachments/file", "<script>"} {
		require.NotContains(t, html.String(), hidden)
	}
	out, err = RedactBuyerHistory(in, BuyerHistorySelection{PrivateNotes: true, AttachmentIDs: []uuid.UUID{fileID}})
	require.NoError(t, err)
	html.Reset()
	require.NoError(t, WriteBuyerHistoryHTML(&html, out))
	require.Contains(t, html.String(), "&lt;script&gt;Private note&lt;/script&gt;")
	require.Contains(t, html.String(), "attachments/file-01.pdf")
	token, err := BuyerPreviewToken(out, []string{"private version a"})
	require.NoError(t, err)
	newToken, err := BuyerPreviewToken(out, []string{"private version b"})
	require.NoError(t, err)
	require.NotEqual(t, token, newToken)
	_, err = RedactBuyerHistory(in, BuyerHistorySelection{AttachmentIDs: []uuid.UUID{uuid.New()}})
	require.ErrorIs(t, err, ErrOwnershipCost)
}

func TestOwnershipCSVFiltersCategoriesAndQuotesSpreadsheetInput(t *testing.T) {
	var out bytes.Buffer
	a := CostAmount{Currency: "usd", Exponent: 2}
	event := CostEvent{Title: "\t=cmd", Portions: []CostPortion{{CostRepair, &a}, {CostMaintenance, nil}}}
	require.NoError(t, WriteOwnershipCSV(&out, CostPeriod{From: "2025-01-01"}, CostRepair, []CostEvent{event}))
	s := out.String()
	require.Contains(t, s, "'\t=cmd,repair,expense,0.00,USD")
	require.NotContains(t, s, ",maintenance,expense")
	require.Contains(t, s, "excluded,financing,separate_tax_accounting,tolls,parking,insurance")
}

func TestReviewUnknownMixedVisitAppearsInEachCategory(t *testing.T) {
	var ledger CostLedger
	const day = "2025-02-01"
	lines := []CostPortion{{Category: CostRepair}, {Category: CostMaintenance}, {Category: CostRepair}}
	event := CostEvent{CostEventKey: CostEventKey{Source: CostVisitSource, ID: uuid.New()}, Date: day, DateTo: day,
		Portions: ServiceCostPortions(nil, lines)}
	require.Equal(t, []CostPortion{{Category: CostRepair}, {Category: CostMaintenance}}, event.Portions)
	ledger.Record(event)
	ledger.Record(event)
	for _, category := range []CostCategory{"", CostRepair, CostMaintenance} {
		require.Len(t, ledger.Events(CostPeriod{}, category), 1)
		totals := ledger.Total(CostPeriod{}, category)
		require.Equal(t, 1, totals.MissingAmounts)
		require.Empty(t, totals.Amounts)
	}
	require.Empty(t, ledger.Events(CostPeriod{}, CostModification))
	require.Zero(t, ledger.Total(CostPeriod{}, CostModification).MissingAmounts)
	require.Equal(t, []CostPortion{{Category: CostMaintenance}}, ServiceCostPortions(nil, nil))
}

func TestAdaptiveOwnershipExample(t *testing.T) {
	// A05. The winter service and fill are already part of the $3,200.
	var ledger CostLedger
	usd := func(n int64) *CostAmount { return &CostAmount{Currency: "usd", Exponent: 2, Minor: n} }
	period := CostPeriod{From: "2026-01-01", To: "2026-12-31"}
	record := func(day string, portions ...CostPortion) CostEvent {
		event := CostEvent{CostEventKey: CostEventKey{Source: CostExpenseSource, ID: uuid.New()}, Date: day, DateTo: day, Portions: portions}
		ledger.Record(event)
		return event
	}
	record("2026-10-01", CostPortion{CostMaintenance, usd(297315)})
	repair := record("2026-12-19", CostPortion{CostMaintenance, usd(12650)}, CostPortion{CostRepair, usd(5800)})
	record("2026-12-26", CostPortion{CostFuel, usd(4235)})
	ledger.Record(repair)
	require.Equal(t, []CurrencyTotal{{"usd", "3200.00"}}, ledger.Total(period, "").Amounts)
	cost := ledger.LifecycleCost(period, usd(2450000), usd(1580000), false)
	require.Equal(t, "estimated", cost.Basis)
	require.Equal(t, []CurrencyTotal{{"usd", "11900.00"}}, cost.Ownership)
	require.True(t, ledger.LifecycleCost(period, usd(2450000), nil, true).Partial)
	require.False(t, ledger.LifecycleCost(period, usd(2450000), usd(0), true).Partial)
}
