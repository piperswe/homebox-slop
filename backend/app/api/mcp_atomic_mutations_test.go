package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	testMCPVersionKey = "ifUpdatedAt"
	testMCPSplitQty   = "splitQuantity"
)

func TestMCPVersionedUpdateRollbackAndOffset(t *testing.T) {
	o := newMCPOwner(t)
	id := o.create("items_create", map[string]any{"name": "Versioned item", testEnergyQuantity: 5})
	// Simulate a legacy SQLite row persisted in local time, not UTC.
	local := time.Date(2026, 1, 2, 3, 4, 5, 123000000, time.FixedZone("CST", -6*60*60))
	require.NoError(t, o.a.db.Entity.UpdateOneID(id).SetUpdatedAt(local).Exec(repo.FixtureCtx(t.Context())))
	var item map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_get", map[string]any{"id": id.String()})), &item))
	version := item["updatedAt"]
	_, failed := o.callAs(o.token, "items_update", map[string]any{
		"id": id.String(), testMCPVersionKey: version, testEnergyQuantity: -1,
	})
	require.True(t, failed)
	after, err := o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, id)
	require.NoError(t, err)
	assert.True(t, after.UpdatedAt.Equal(local))
	assert.InDelta(t, 5.0, after.Quantity, 0)

	o.ok("items_update", map[string]any{"id": id.String(), testMCPVersionKey: version, testEnergyQuantity: 3})
	o.fails("items_update", map[string]any{"id": id.String(), testMCPVersionKey: version, testEnergyQuantity: 2}, "conflict")
}

func TestMCPAtomicSplitRejectsInvalidPlacement(t *testing.T) {
	o := newMCPOwner(t)
	a := o.create("locations_create", map[string]any{"name": "Bin A"})
	b := o.create("locations_create", map[string]any{"name": "Bin B"})
	id := o.create("items_create", map[string]any{
		"name": "Cable lot", testEnergyQuantity: 5, "purchasePrice": 50, "estimatedMarketValue": 50,
		keyParentID: a.String(),
	})
	before, err := o.a.repos.Entities.GetAll(t.Context(), o.gid)
	require.NoError(t, err)
	_, failed := o.callAs(o.token, "items_split", map[string]any{
		"id": id.String(), testMCPSplitQty: 2, keyParentID: a.String(), "locationId": b.String(),
	})
	require.True(t, failed)
	after, err := o.a.repos.Entities.GetAll(t.Context(), o.gid)
	require.NoError(t, err)
	assert.Len(t, after, len(before))
	src, err := o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, id)
	require.NoError(t, err)
	assert.InDelta(t, 5.0, src.Quantity, 0)
	assert.InDelta(t, 50.0, src.PurchasePrice, 0)
	require.NotNil(t, src.EstimatedMarketValue)
	assert.InDelta(t, 50.0, *src.EstimatedMarketValue, 0)

	var result struct {
		Source repo.EntityOut `json:"source"`
		Split  repo.EntityOut `json:"splitRecord"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_split", map[string]any{
		"id": id.String(), testMCPSplitQty: 2, keyParentID: b.String(),
	})), &result))
	assert.InDelta(t, 5.0, result.Source.Quantity+result.Split.Quantity, 0)
	assert.InDelta(t, 50.0, result.Source.PurchasePrice+result.Split.PurchasePrice, 0)
	require.NotNil(t, result.Source.EstimatedMarketValue)
	require.NotNil(t, result.Split.EstimatedMarketValue)
	assert.InDelta(t, 50.0, *result.Source.EstimatedMarketValue+*result.Split.EstimatedMarketValue, 0)
}

func TestMCPBatchMoveSameParentPreservesLocation(t *testing.T) {
	o := newMCPOwner(t)
	a := o.create("locations_create", map[string]any{"name": "Bin A"})
	b := o.create("locations_create", map[string]any{"name": "Bin B"})
	device := o.create("items_create", map[string]any{"name": "Device", keyParentID: b.String()})
	cable := o.create("items_create", map[string]any{"name": "Cable", keyParentID: device.String(), "locationId": a.String()})
	o.ok("items_batch_move", map[string]any{"ids": []string{cable.String()}, keyParentID: device.String()})
	got, err := o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, cable)
	require.NoError(t, err)
	require.NotNil(t, got.LocationID)
	assert.Equal(t, a, *got.LocationID)
	o.ok("items_batch_move", map[string]any{"ids": []string{cable.String()}, keyParentID: b.String()})
	got, err = o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, cable)
	require.NoError(t, err)
	assert.Nil(t, got.LocationID)
	require.NotNil(t, got.Parent)
	assert.Equal(t, b, got.Parent.ID)
}

func TestMCPRepositoryVersionedWritesRejectStaleSnapshot(t *testing.T) {
	o := newMCPOwner(t)
	id := o.create("items_create", map[string]any{"name": "Versioned item", testEnergyQuantity: 5})
	snapshot, err := o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, id)
	require.NoError(t, err)
	stale, err := snapshot.AsUpdate()
	require.NoError(t, err)
	fresh := stale
	fresh.Notes = "Concurrent note"
	_, err = o.a.repos.Entities.UpdateByGroupVersioned(t.Context(), o.gid, fresh, snapshot.UpdatedAt)
	require.NoError(t, err)
	stale.Quantity = 3
	_, err = o.a.repos.Entities.UpdateByGroupVersioned(t.Context(), o.gid, stale, snapshot.UpdatedAt)
	require.ErrorIs(t, err, repo.ErrOptimisticConflict)
	before, err := o.a.repos.Entities.GetAll(t.Context(), o.gid)
	require.NoError(t, err)
	_, _, err = o.a.repos.Entities.SplitByGroup(t.Context(), o.gid, stale, snapshot.UpdatedAt, repo.DuplicateOptions{}, func(_ repo.EntityOut, update *repo.EntityUpdate) error {
		update.Quantity = 2
		return nil
	})
	require.ErrorIs(t, err, repo.ErrOptimisticConflict)
	after, err := o.a.repos.Entities.GetAll(t.Context(), o.gid)
	require.NoError(t, err)
	assert.Len(t, after, len(before))
	current, err := o.a.repos.Entities.GetOneByGroup(t.Context(), o.gid, id)
	require.NoError(t, err)
	assert.Equal(t, "Concurrent note", current.Notes)
	assert.InDelta(t, 5.0, current.Quantity, 0)
}
