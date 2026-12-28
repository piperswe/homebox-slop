package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// The production SQL remains the authority for resulting-value constraints.
// Verify both migrated engines reject out-of-range additive Ent mutations.
func TestGarageWheelItemAdditiveConstraintsOnMigratedSchema(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			g, err := f.repos.Groups.GroupCreate(ctx, "Synthetic wheel constraints", uuid.Nil)
			require.NoError(t, err)
			item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Wheel fixture", Quantity: 1})
			require.NoError(t, err)
			wheel, err := f.client.GarageWheelItem.Create().SetItemID(item.ID).SetKind("tire").SetWarrantyMonths(12).SetRevision(2).Save(ctx)
			require.NoError(t, err)
			assertValues := func(warranty, revision int) {
				t.Helper()
				row, err := f.client.GarageWheelItem.Get(ctx, wheel.ID)
				require.NoError(t, err)
				require.Equal(t, warranty, row.WarrantyMonths)
				require.Equal(t, revision, row.Revision)
			}
			require.Error(t, f.client.GarageWheelItem.UpdateOneID(wheel.ID).AddWarrantyMonths(-13).AddRevision(1).Exec(ctx))
			assertValues(12, 2)
			require.Error(t, f.client.GarageWheelItem.Update().Where(garagewheelitem.ID(wheel.ID)).AddRevision(-2).AddWarrantyMonths(1).Exec(ctx))
			assertValues(12, 2)
			require.Error(t, f.client.GarageWheelItem.UpdateOneID(wheel.ID).AddWarrantyMonths(1189).Exec(ctx))
			assertValues(12, 2)
			require.NoError(t, f.client.GarageWheelItem.UpdateOneID(wheel.ID).AddWarrantyMonths(-12).AddRevision(-1).Exec(ctx))
			assertValues(0, 1)
			require.NoError(t, f.client.GarageWheelItem.Update().Where(garagewheelitem.ID(wheel.ID)).AddWarrantyMonths(1).AddRevision(1).Exec(ctx))
			assertValues(1, 2)
		})
	}
}
