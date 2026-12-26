package garage

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func testStockQuantity(t *testing.T, value string) StockQuantity {
	t.Helper()
	quantity, err := ParseStockQuantity(value)
	require.NoError(t, err)
	return quantity
}

func TestStockMovementsReverseExactlyAndValidateNetBalance(t *testing.T) {
	item, changed, moved := uuid.New(), uuid.New(), uuid.New()
	first, second := uuid.New(), uuid.New()
	active := []StockMovement{
		{ID: first, LineID: changed, ItemID: item, Delta: -testStockQuantity(t, "1.125")},
		{ID: second, LineID: moved, ItemID: item, Delta: -testStockQuantity(t, "0.375")},
	}
	balances := map[uuid.UUID]StockQuantity{item: 0}
	updated := []StockUse{
		{LineID: changed, ItemID: item, Quantity: testStockQuantity(t, "0.375")},
		{LineID: moved, ItemID: item, Quantity: testStockQuantity(t, "1.125")},
	}
	plan, err := PlanStockMovements(balances, active, updated)
	require.NoError(t, err)
	require.Len(t, plan.Movements, 4)
	require.Equal(t, StockQuantity(0), plan.Balances[item])
	require.ElementsMatch(t, []uuid.UUID{first, second}, []uuid.UUID{plan.Movements[0].ReversalOf, plan.Movements[1].ReversalOf})
	for _, movement := range plan.Movements[2:] {
		require.Equal(t, uuid.Nil, movement.ReversalOf)
		require.Negative(t, movement.Delta)
	}
	updated[0].Quantity++
	_, err = PlanStockMovements(balances, active, updated)
	require.ErrorIs(t, err, ErrStockConflict)
	plan, err = PlanStockMovements(balances, active, nil)
	require.NoError(t, err)
	require.Len(t, plan.Movements, 2)
	require.Equal(t, testStockQuantity(t, "1.5"), plan.Balances[item])
	plan, err = PlanStockMovements(plan.Balances, nil, nil)
	require.NoError(t, err)
	require.Empty(t, plan.Movements)
	require.Empty(t, plan.Balances)
}

func TestStockQuantityInventoryPrecision(t *testing.T) {
	qty := testStockQuantity(t, "013.012000")
	require.Equal(t, "13.012", qty.String())
	require.Equal(t, "-13.012", (-qty).String())
	require.Equal(t, "-0.000001", StockQuantity(-1).String())
	value, err := qty.InventoryQuantity()
	require.NoError(t, err)
	restored, err := StockQuantityFromInventory(value)
	require.NoError(t, err)
	require.Equal(t, qty, restored)

	_, err = testStockQuantity(t, "999999999999.000001").InventoryQuantity()
	require.ErrorIs(t, err, ErrStockInput)
	_, err = StockQuantityFromInventory(0.0000001)
	require.ErrorIs(t, err, ErrStockInput)
	_, err = StockQuantityFromInventory(math.Inf(1))
	require.ErrorIs(t, err, ErrStockInput)
}
