package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
)

// Both schema creation paths must reject invalid resulting values from
// additive Ent mutations, not just invalid absolute Set values.
func TestGarageWheelItemAdditiveConstraintsAcrossSchemaCreationPaths(t *testing.T) {
	checkGarageConstraintParity(t, func(t *testing.T, c *ent.Client) {
		ctx := t.Context()
		_, host, part := garageConstraintItems(t, c)
		first, err := c.GarageWheelItem.Create().SetItemID(host).SetKind("tire").SetWarrantyMonths(12).SetRevision(2).Save(ctx)
		require.NoError(t, err)
		second, err := c.GarageWheelItem.Create().SetItemID(part).SetKind("tire").SetWarrantyMonths(24).SetRevision(3).Save(ctx)
		require.NoError(t, err)
		assertValues := func(id uuid.UUID, warranty, revision int) {
			t.Helper()
			row, err := c.GarageWheelItem.Get(ctx, id)
			require.NoError(t, err)
			require.Equal(t, warranty, row.WarrantyMonths)
			require.Equal(t, revision, row.Revision)
		}
		assertConstraint := func(err error) {
			t.Helper()
			require.True(t, ent.IsConstraintError(err), "expected database constraint violation, got %v", err)
			assertValues(first.ID, 12, 2)
			assertValues(second.ID, 24, 3)
		}
		assertConstraint(c.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-13).AddRevision(1).Exec(ctx))
		assertConstraint(c.GarageWheelItem.UpdateOneID(first.ID).AddRevision(-2).AddWarrantyMonths(1).Exec(ctx))
		assertConstraint(c.GarageWheelItem.UpdateOneID(first.ID).AddRevision(-3).Exec(ctx))
		assertConstraint(c.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(1189).Exec(ctx))
		// A single invalid row must reject a multi-row update atomically,
		// even when the same delta is valid for the other row.
		assertConstraint(c.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddWarrantyMonths(-13).Exec(ctx))
		assertConstraint(c.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddRevision(-2).Exec(ctx))
		require.NoError(t, c.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-12).AddRevision(-1).Exec(ctx))
		assertValues(first.ID, 0, 1)
		require.NoError(t, c.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddWarrantyMonths(1).AddRevision(1).Exec(ctx))
		assertValues(first.ID, 1, 2)
		assertValues(second.ID, 25, 4)
	})
}
