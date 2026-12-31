package main

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	testItemPriceDryRun    = "dryRun"
	testItemPurchaseFrom   = "purchaseFrom"
	testSoldPrice          = "soldPrice"
	testPurchasePriceKnown = "purchasePriceKnown"
	testSoldPriceKnown     = "soldPriceKnown"
)

type priceBatchRow struct {
	ID     uuid.UUID
	Status string
	Error  string
}

func callPriceBatch(t *testing.T, o *mcpOwner, tool, key string, row map[string]any, dryRun bool) priceBatchRow {
	t.Helper()
	var result struct{ Results []priceBatchRow }
	args := map[string]any{key: []any{row}, testItemPriceDryRun: dryRun}
	require.NoError(t, json.Unmarshal([]byte(o.ok(tool, args)), &result))
	require.Len(t, result.Results, 1)
	return result.Results[0]
}

func TestMCPItemPriceKnown(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "single"
		if batch {
			name = "batch"
		}
		t.Run(name, func(t *testing.T) {
			o := newContactOwner(t)
			enableTestGarage(t, o)
			create := func(args map[string]any) uuid.UUID {
				t.Helper()
				if !batch {
					return o.create("items_create", args)
				}
				preview := callPriceBatch(t, o, "items_batch_create", "items", args, true)
				require.Equal(t, "would_create", preview.Status, preview.Error)
				require.Equal(t, uuid.Nil, preview.ID)
				result := callPriceBatch(t, o, "items_batch_create", "items", args, false)
				require.Equal(t, "created", result.Status, result.Error)
				require.NotEqual(t, uuid.Nil, result.ID)
				return result.ID
			}
			get := func(id uuid.UUID) repo.EntityOut {
				t.Helper()
				var out repo.EntityOut
				require.NoError(t, json.Unmarshal([]byte(o.ok("items_get", map[string]any{"id": id})), &out))
				return out
			}
			update := func(id uuid.UUID, fields map[string]any) {
				t.Helper()
				args := maps.Clone(fields)
				args["id"] = id
				if !batch {
					o.ok("items_update", args)
					return
				}
				before := get(id)
				preview := callPriceBatch(t, o, "items_batch_update", "updates", args, true)
				require.Equal(t, "would_update", preview.Status, preview.Error)
				require.Equal(t, before, get(id))
				result := callPriceBatch(t, o, "items_batch_update", "updates", args, false)
				require.Equal(t, "updated", result.Status, result.Error)
			}
			checkPrices := func(id uuid.UUID, purchase, sold float64, purchaseKnown, soldKnown bool) {
				t.Helper()
				item := get(id)
				var rest repo.EntityOut
				o.get("/entities/"+id.String(), &rest)
				for _, out := range []repo.EntityOut{item, rest} {
					require.InDelta(t, purchase, out.PurchasePrice, 0)
					require.InDelta(t, sold, out.SoldPrice, 0)
					require.Equal(t, purchaseKnown, out.PurchasePriceKnown)
					require.Equal(t, soldKnown, out.SoldPriceKnown)
				}
			}
			checkReports := func(id uuid.UUID, priced int, spend float64, purchase, sold *int64) {
				t.Helper()
				var summary struct {
					Priced     int
					TotalSpend float64
				}
				require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_spend_summary", nil)), &summary))
				require.Equal(t, priced, summary.Priced)
				require.InDelta(t, spend, summary.TotalSpend, 0)
				var report repo.OwnershipReport
				require.NoError(t, json.Unmarshal([]byte(o.ok(ownershipMCPReport, map[string]any{"id": id})), &report))
				checkAmount := func(want *int64, amount *garage.CostAmount) {
					t.Helper()
					if want == nil {
						require.Nil(t, amount)
						return
					}
					require.NotNil(t, amount)
					require.Equal(t, *want, amount.Minor)
				}
				checkAmount(purchase, report.Purchase)
				checkAmount(sold, report.RecordedSalePrice)
			}

			zero := int64(0)
			// Exercise flag-only create, the legacy default, and nonzero create.
			free := create(map[string]any{"name": "Free", testPurchasePriceKnown: true, testSoldPriceKnown: true})
			checkPrices(free, 0, 0, true, true)
			checkReports(free, 1, 0, &zero, &zero)
			update(free, map[string]any{testKeyPurchasePrice: 0, testSoldPrice: 0, "notes": "Keep known zero"})
			checkPrices(free, 0, 0, true, true)
			update(free, map[string]any{testPurchasePriceKnown: false})
			checkPrices(free, 0, 0, false, true)
			checkReports(free, 0, 0, nil, &zero)
			update(free, map[string]any{testSoldPriceKnown: false})
			checkPrices(free, 0, 0, false, false)
			checkReports(free, 0, 0, nil, nil)

			receipt := create(map[string]any{"name": "Receipt item"})
			checkPrices(receipt, 0, 0, false, false)
			update(receipt, map[string]any{
				testKeyPurchasePrice: 42.50, testPurchasePriceKnown: true, testItemPurchaseFrom: "Receipt vendor",
				testMergePurchaseDate: "2025-06-01", testSoldPrice: 20, testSoldPriceKnown: true, "soldDate": "2025-06-02",
			})
			checkPrices(receipt, 42.50, 20, true, true)
			update(receipt, map[string]any{"name": "Verified receipt item"})
			checkPrices(receipt, 42.50, 20, true, true)
			item := get(receipt)
			require.Equal(t, "Receipt vendor", item.PurchaseFrom)
			require.Equal(t, "2025-06-01", item.PurchaseDate.String())

			update(receipt, map[string]any{testPurchasePriceKnown: false, testSoldPriceKnown: false})
			checkPrices(receipt, 42.50, 20, false, false)
			purchaseMinor, soldMinor := int64(4250), int64(2000)
			checkReports(receipt, 1, 42.50, &purchaseMinor, &soldMinor)
			update(receipt, map[string]any{testKeyPurchasePrice: 0, testSoldPrice: 0, testPurchasePriceKnown: true, testSoldPriceKnown: true})
			checkPrices(receipt, 0, 0, true, true)
			update(receipt, map[string]any{testKeyPurchasePrice: 10, testSoldPrice: 5})
			checkPrices(receipt, 10, 5, false, false)
			update(receipt, map[string]any{testKeyPurchasePrice: 0, testSoldPrice: 0, testPurchasePriceKnown: false, testSoldPriceKnown: false})
			checkPrices(receipt, 0, 0, false, false)
			checkReports(receipt, 0, 0, nil, nil)

			priced := create(map[string]any{
				"name": "Priced", testKeyPurchasePrice: 12, testSoldPrice: 4,
				testPurchasePriceKnown: true, testSoldPriceKnown: true,
			})
			checkPrices(priced, 12, 4, true, true)
		})
	}
}
