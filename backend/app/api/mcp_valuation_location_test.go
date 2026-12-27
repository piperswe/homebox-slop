package main

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const testMCPValuationLocationIDs = "locationIds"

func TestMCPValuationFollowsResolvedLocation(t *testing.T) {
	o := newMCPOwner(t)
	garage := o.location("Valuation Garage", uuid.Nil)
	attic := o.location("Valuation Attic", uuid.Nil)
	box := o.item("Valuation Box", garage)
	inner := o.create("items_create", map[string]any{
		"name": "Valuation Inner", keyParentID: box, keyLocationID: attic,
	})
	_ = o.create("items_create", map[string]any{
		"name": "Valuation Cable", keyParentID: inner, "purchasePrice": 25,
	})
	for _, tc := range []struct {
		args map[string]any
		want float64
	}{
		{map[string]any{"excludeLocationIds": []uuid.UUID{garage}}, 0},
		{map[string]any{"excludeLocationIds": []uuid.UUID{attic}}, 25},
		{map[string]any{testMCPValuationLocationIDs: []uuid.UUID{garage}}, 25},
		{map[string]any{testMCPValuationLocationIDs: []uuid.UUID{attic}}, 0},
	} {
		var out struct {
			Totals struct {
				PurchaseTotal float64 `json:"purchaseTotal"`
			} `json:"totals"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", tc.args)), &out))
		require.InDelta(t, tc.want, out.Totals.PurchaseTotal, 0)
	}
}
