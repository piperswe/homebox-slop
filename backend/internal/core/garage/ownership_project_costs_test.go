package garage

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRestorationCostRollup(t *testing.T) {
	budget := &CostAmount{Currency: "usd", Exponent: 2, Minor: 100_000}
	tasks := []RestorationPlanningCost{
		{Estimate: &CostAmount{Currency: "usd", Exponent: 2, Minor: 4_000}},
		{Estimate: &CostAmount{Currency: "usd", Exponent: 2, Minor: 3_000},
			Commitment: &CostAmount{Currency: "usd", Exponent: 2, Minor: 0}},
		{Commitment: &CostAmount{Currency: "jpy", Exponent: 0, Minor: 6000}},
		{Estimate: &CostAmount{Currency: "usd", Exponent: 2, Minor: 20_000}, Complete: true},
		{},
	}
	actual := CostTotals{Amounts: []CurrencyTotal{{Currency: "usd", Amount: "42.00"}}}
	active := RestorationCostRollup(budget, tasks, actual, true)
	require.Equal(t, budget, active.Budget)
	require.Equal(t, actual, active.Actual)
	require.Equal(t, []CurrencyTotal{{Currency: "usd", Amount: "270.00"}}, active.Estimates)
	require.Equal(t, []CurrencyTotal{{Currency: "jpy", Amount: "6000"}, {Currency: "usd", Amount: "0.00"}}, active.Commitments)
	require.Equal(t, []CurrencyTotal{{Currency: "jpy", Amount: "6000"}, {Currency: "usd", Amount: "40.00"}}, active.Projected)
	require.Equal(t, 1, active.Unpriced)

	retired := RestorationCostRollup(budget, tasks, actual, false)
	require.Equal(t, active.Actual, retired.Actual)
	require.Empty(t, retired.Projected)
	require.Zero(t, retired.Unpriced)
}
