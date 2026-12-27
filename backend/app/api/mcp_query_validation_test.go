package main

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testMCPPageSize    = "pageSize"
	testMCPNumberValue = "numberValue"
	testMCPIsLocation  = "isLocation"
	testMCPTagIDs      = "tagIds"
)

func TestMCPInventoryPaginationAndAssets(t *testing.T) {
	o := newMCPOwner(t)
	item := o.create("items_create", map[string]any{"name": "An item"})
	for _, tool := range []string{"inventory_query", "items_list"} {
		o.fails(tool, map[string]any{"page": 1e18, testMCPPageSize: 100}, "out of range")
		o.fails(tool, map[string]any{"q": "#000-000"}, "invalid asset ID")
		o.fails(tool, map[string]any{"q": "#-1"}, "invalid asset ID")
	}
	badCursor := base64.RawURLEncoding.EncodeToString([]byte(`{"o":-1}`))
	o.fails("inventory_query", map[string]any{"cursor": badCursor}, "out of range")
	for _, bad := range []string{"000-000", "-1", "000--001"} {
		o.fails("assets_get_by_id", map[string]any{"id": bad}, "invalid asset ID")
	}
	asset := o.entity(item).AssetID.String()
	require.NotEmpty(t, asset)
	var result struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("assets_get_by_id", map[string]any{"id": asset})), &result))
	require.Len(t, result.Items, 1)
	assert.Equal(t, item.String(), result.Items[0].ID)
}

func TestMCPItemListSortByAlias(t *testing.T) {
	o := newMCPOwner(t)
	first := o.create("items_create", map[string]any{"name": "A", testEnergyQuantity: 3, testKeyPurchasePrice: 10})
	second := o.create("items_create", map[string]any{"name": "Z", testEnergyQuantity: 1, testKeyPurchasePrice: 20})
	for _, tc := range []struct {
		field string
		want  string
	}{
		{field: testEnergyQuantity, want: second.String()},
		{field: testKeyPurchasePrice, want: first.String()},
	} {
		var result struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("items_list", map[string]any{"sortBy": tc.field, "orderDirection": "asc"})), &result))
		require.Len(t, result.Items, 2)
		assert.Equal(t, tc.want, result.Items[0].ID)
	}
}

func TestMCPRejectOverflowingCustomFieldInteger(t *testing.T) {
	o := newMCPOwner(t)
	id := o.create("items_create", map[string]any{"name": "Meter"})
	_, failed := o.callAs(o.token, "items_custom_fields_set", map[string]any{
		testKeyItemID: id.String(),
		testKeyFields: []map[string]any{{"name": "Count", "type": "number", testMCPNumberValue: 9223372036854775808.0}},
	})
	require.True(t, failed)
	item := o.entity(id)
	assert.Empty(t, item.Fields)
}
