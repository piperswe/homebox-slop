package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestMCPBatchPreviewUsesWriteValidation(t *testing.T) {
	o := newMCPOwner(t)
	at := o.location("Workshop", uuid.Nil)
	elsewhere := o.location("Utility room", uuid.Nil)
	id := o.item("Test item", at)
	initial := o.entity(id)

	update := func(fields map[string]any) map[string]any {
		fields["id"] = id
		return map[string]any{"updates": []any{fields}}
	}
	valuation := func(fields map[string]any) map[string]any {
		fields["id"] = id
		return map[string]any{"entries": []any{fields}}
	}
	type batchRow struct{ Status, Code string }
	run := func(tool string, args map[string]any, dry bool) batchRow {
		t.Helper()
		args["dryRun"] = dry
		var result struct{ Results []batchRow }
		require.NoError(t, json.Unmarshal([]byte(o.ok(tool, args)), &result))
		require.Len(t, result.Results, 1)
		return result.Results[0]
	}
	for _, tc := range []struct {
		name, tool string
		args       map[string]any
	}{
		{"update placement", "items_batch_update", update(map[string]any{keyParentID: at, keyLocationID: elsewhere})},
		{"update tag", "items_batch_update", update(map[string]any{"tagIds": []uuid.UUID{uuid.New()}})},
		{"update date", "items_batch_update", update(map[string]any{"purchaseDate": "wrong-date"})},
		{"update name", "items_batch_update", update(map[string]any{"name": ""})},
		{"move placement", "items_batch_move", map[string]any{"ids": []uuid.UUID{id}, keyParentID: at, keyLocationID: elsewhere}},
		{"valuation justification", "items_batch_set_valuation", valuation(map[string]any{"estimatedMarketValueJustification": strings.Repeat("a", 1001)})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := batchRow{Status: "error", Code: "validation_error"}
			require.Equal(t, want, run(tc.tool, tc.args, true))
			require.Equal(t, want, run(tc.tool, tc.args, false))
			require.Equal(t, initial, o.entity(id))
		})
	}
	const updatedName = "Renamed item"
	updateArgs := update(map[string]any{"name": updatedName})
	moveArgs := map[string]any{"ids": []uuid.UUID{id}, keyLocationID: elsewhere}
	valuationArgs := valuation(map[string]any{testKeyEMV: 10})
	require.Equal(t, batchRow{Status: "would_update"}, run("items_batch_update", updateArgs, true))
	require.Equal(t, batchRow{Status: "would_move"}, run("items_batch_move", moveArgs, true))
	require.Equal(t, batchRow{Status: "would_update"}, run("items_batch_set_valuation", valuationArgs, true))
	o.fails("items_batch_set_valuation", valuation(map[string]any{testKeyEMV: 1, "name": "Rename through valuation"}), "name")
	require.Equal(t, initial, o.entity(id))

	require.Equal(t, batchRow{Status: "updated"}, run("items_batch_update", updateArgs, false))
	require.Equal(t, batchRow{Status: "moved"}, run("items_batch_move", moveArgs, false))
	require.Equal(t, batchRow{Status: "updated"}, run("items_batch_set_valuation", valuationArgs, false))
	current := o.entity(id)
	require.Equal(t, updatedName, current.Name)
	require.Equal(t, elsewhere, current.Location.ID)
	require.NotNil(t, current.EstimatedMarketValue)
	require.InDelta(t, 10, *current.EstimatedMarketValue, 0)
}

func TestMCPBatchGetFullResolvesInheritedAndExplicitLocations(t *testing.T) {
	o := newMCPOwner(t)
	root := o.location("Workshop", uuid.Nil)
	nested := o.location("Cabinet", root)
	container := o.item("Case", root)
	inherited := o.item("Socket", container)
	explicit := o.create("items_create", map[string]any{"name": "Wrench", keyParentID: container, keyLocationID: nested})
	locationTag := o.create("tags_create", map[string]any{"name": "Tools"})
	locationPatch, err := o.entity(nested).AsUpdate()
	require.NoError(t, err)
	locationPatch.TagIDs = []uuid.UUID{locationTag}
	_, err = o.a.repos.Entities.UpdateByGroup(t.Context(), o.gid, locationPatch)
	require.NoError(t, err)

	for _, id := range []uuid.UUID{inherited, explicit} {
		stored := o.entity(id)
		var single repo.EntityOut
		require.NoError(t, json.Unmarshal([]byte(o.ok("items_get", map[string]any{"id": id})), &single))
		for _, args := range []map[string]any{
			{"ids": []uuid.UUID{id}}, {"assetIds": []string{stored.AssetID.String()}},
		} {
			var batch struct {
				Results []struct{ Item repo.EntityOut }
			}
			require.NoError(t, json.Unmarshal([]byte(o.ok("items_batch_get", args)), &batch))
			require.Len(t, batch.Results, 1)
			require.NotNil(t, single.Location)
			require.Equal(t, single.Location, batch.Results[0].Item.Location)
			require.Equal(t, single.LocationID, batch.Results[0].Item.LocationID)
		}
	}
}
