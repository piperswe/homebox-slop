package repo

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

// A pre-existing invalid row (e.g. an old database without the current CHECK
// constraints) must be rejected by read paths rather than dereferencing nil.
func TestValidateStoredInvoice(t *testing.T) {
	for _, row := range []*ent.ServiceInvoice{
		{}, {PriceCurrency: new("usd")}, {TotalMinor: new(int64(100))},
	} {
		require.Error(t, validateStoredInvoice(row))
	}
	row := &ent.ServiceInvoice{PriceCurrency: new("usd"), TransactionCurrency: new("cad"), TotalMinor: new(int64(100)), CurrencyExponent: 2}
	require.NoError(t, validateStoredInvoice(row))
	require.Equal(t, "cad", invoiceCurrency(row))
	require.Empty(t, invoiceCurrency(&ent.ServiceInvoice{}))
}

func TestValidateStoredExpenseConversion(t *testing.T) {
	row := &ent.GarageExpense{Currency: "cad", ConvertedMinor: new(int64(90))}
	require.ErrorIs(t, validateStoredExpenseConversion(row, "usd"), garage.ErrOwnershipCost)
	row.CollectionCurrency = new("eur")
	require.ErrorIs(t, validateStoredExpenseConversion(row, "usd"), garage.ErrOwnershipCost)
	row.CollectionCurrency = new("usd")
	require.NoError(t, validateStoredExpenseConversion(row, "usd"))
	row.ConvertedMinor = nil
	row.CollectionCurrency = nil
	require.NoError(t, validateStoredExpenseConversion(row, "usd"))
}
