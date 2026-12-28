package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
)

// Ent-created schemas (used by repository tests and tooling) must enforce
// the same resulting-value constraints as the deployed SQL migrations.
func TestGarageWheelItemUpdateRejectsInvalidAdditions(t *testing.T) {
	ctx := t.Context()
	items := useEntities(t, 2)
	first, err := tClient.GarageWheelItem.Create().SetItemID(items[0].ID).SetKind("tire").SetWarrantyMonths(12).SetRevision(2).Save(ctx)
	require.NoError(t, err)
	second, err := tClient.GarageWheelItem.Create().SetItemID(items[1].ID).SetKind("tire").SetWarrantyMonths(24).SetRevision(3).Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := tClient.GarageWheelItem.Delete().Where(garagewheelitem.IDIn(first.ID, second.ID)).Exec(context.Background())
		require.NoError(t, err)
	})
	assertValues := func(id uuid.UUID, warranty, revision int) {
		t.Helper()
		row, err := tClient.GarageWheelItem.Get(ctx, id)
		require.NoError(t, err)
		require.Equal(t, warranty, row.WarrantyMonths)
		require.Equal(t, revision, row.Revision)
	}
	// Both generated mutation builders bypass field validators for additive
	// changes. Invalid results must fail atomically, including bulk updates
	// where only one matching row would violate the constraint.
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-13).AddRevision(1).Exec(ctx))
	assertValues(first.ID, 12, 2)
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddRevision(-2).AddWarrantyMonths(1).Exec(ctx))
	assertValues(first.ID, 12, 2)
	require.Error(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddWarrantyMonths(-13).Exec(ctx))
	assertValues(first.ID, 12, 2)
	assertValues(second.ID, 24, 3)
	require.Error(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddRevision(-2).Exec(ctx))
	assertValues(first.ID, 12, 2)
	assertValues(second.ID, 24, 3)
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(1189).Exec(ctx))
	assertValues(first.ID, 12, 2)

	require.NoError(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-12).AddRevision(-1).Exec(ctx))
	assertValues(first.ID, 0, 1)
	require.NoError(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddRevision(1).AddWarrantyMonths(1).Exec(ctx))
	assertValues(first.ID, 1, 2)
	assertValues(second.ID, 25, 4)
}
