package cables

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCableAllocation(t *testing.T) {
	a := Allocation{Purchase: 100, Market: new(int64(101)), Sold: 98, PurchaseKnown: true}
	rows, err := a.Allocate([]int64{1, 1, 1})
	require.NoError(t, err)
	require.Equal(t, []int64{33, 34, 33}, []int64{rows[0].Purchase, rows[1].Purchase, rows[2].Purchase})
	require.Equal(t, *a.Market, *rows[0].Market+*rows[1].Market+*rows[2].Market)
	require.Equal(t, a.Sold, rows[0].Sold+rows[1].Sold+rows[2].Sold)
	for _, row := range rows {
		require.True(t, row.PurchaseKnown)
		require.False(t, row.SoldKnown)
	}
	for _, bad := range [][]int64{nil, {0}, {1, -1}, {math.MaxInt64, 1}} {
		_, err = a.Allocate(bad)
		require.ErrorIs(t, err, ErrInvalid)
	}
	cents, err := MinorUnits(19.99, 2)
	require.NoError(t, err)
	require.Equal(t, int64(1999), cents)
	for _, bad := range []float64{0.001, math.NaN(), math.Inf(1)} {
		_, err = MinorUnits(bad, 2)
		require.ErrorIs(t, err, ErrInvalid)
	}
}

// A repeated request is found by the digest of its JSON, for a day after it.
func TestCableAllocationKeepsItsOldForm(t *testing.T) {
	const old = `{"purchase":100,"market":null,"sold":0}`
	var a Allocation
	require.NoError(t, json.Unmarshal([]byte(old), &a))
	raw, err := json.Marshal(a)
	require.NoError(t, err)
	require.JSONEq(t, old, string(raw))
	require.Equal(t, old, string(raw))
}

func TestCableCutAllocation(t *testing.T) {
	a := Allocation{Purchase: 10000}
	balance := int64(10000)
	plan, err := a.PlanCut(&balance, 2000, 50)
	require.NoError(t, err)
	require.Equal(t, int64(7950), *plan.RemainingMM)
	require.Equal(t, int64(2050), plan.Output.Purchase)
	require.Equal(t, a.Purchase, plan.Output.Purchase+plan.Spool.Purchase)
	require.Nil(t, plan.Output.Market)
	_, err = a.PlanCut(nil, 2000, 50)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = a.PlanCut(&balance, 2000, math.MaxInt64)
	require.ErrorIs(t, err, ErrInvalid)
	a.Purchase = 1 << 51
	balance = 1000000000
	plan, err = a.PlanCut(&balance, balance, 0)
	require.NoError(t, err)
	require.Equal(t, a, plan.Output)
	require.Zero(t, plan.Spool.Purchase)
}
