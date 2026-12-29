package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEntitySubtreeValue(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			group, err := f.repos.Groups.GroupCreate(ctx, "Inventory", uuid.Nil)
			require.NoError(t, err)
			other, err := f.repos.Groups.GroupCreate(ctx, "Other inventory", uuid.Nil)
			require.NoError(t, err)
			locationType, err := f.repos.EntityTypes.GetDefault(ctx, group.ID, true)
			require.NoError(t, err)
			entities := f.repos.Entities
			location := func(name string, parent uuid.UUID) uuid.UUID {
				t.Helper()
				out, err := entities.Create(ctx, group.ID, repo.EntityCreate{Name: name, EntityTypeID: locationType.ID, ParentID: parent})
				require.NoError(t, err)
				return out.ID
			}
			item := func(name string, parent, override uuid.UUID, price float64) uuid.UUID {
				t.Helper()
				out, err := entities.Create(ctx, group.ID, repo.EntityCreate{
					Name: name, ParentID: parent, LocationID: override, Quantity: 3,
				})
				require.NoError(t, err)
				require.NoError(t, f.client.Entity.UpdateOneID(out.ID).SetPurchasePrice(price).Exec(repo.FixtureCtx(ctx)))
				return out.ID
			}
			value := func(id uuid.UUID, want float64) {
				t.Helper()
				out, err := entities.GetOneByGroup(ctx, group.ID, id)
				require.NoError(t, err)
				require.NotNil(t, out.TotalPrice)
				require.InDelta(t, want, *out.TotalPrice, 0.000001)
			}

			attic := location("Attic", uuid.Nil)
			basement := location("Basement", uuid.Nil)
			shelf := location("Shelf", attic)
			drawer := location("Drawer", shelf)
			empty := location("Empty", attic)
			box := item("Box", attic, uuid.Nil, 10)
			remote := item("Remote", box, basement, 40)
			inherited := item("Inherited", remote, uuid.Nil, 30)
			estimated := item("Estimated", drawer, uuid.Nil, 100)
			require.NoError(t, f.client.Entity.UpdateOneID(estimated).SetEstimatedMarketValue(20).Exec(repo.FixtureCtx(ctx)))
			free := item("Zero estimate", box, uuid.Nil, 100)
			require.NoError(t, f.client.Entity.UpdateOneID(free).SetEstimatedMarketValue(0).Exec(repo.FixtureCtx(ctx)))
			item("Outside", basement, uuid.Nil, 11)
			overrideIn := item("Stored in the attic", remote, attic, 2)

			archived := item("Archived", box, uuid.Nil, 50)
			require.NoError(t, f.client.Entity.UpdateOneID(archived).SetArchived(true).Exec(repo.FixtureCtx(ctx)))
			item("Active descendant", archived, uuid.Nil, 7)
			sold := item("Sold", attic, uuid.Nil, 50)
			require.NoError(t, f.client.Entity.UpdateOneID(sold).SetSoldDate(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)).Exec(repo.FixtureCtx(ctx)))
			disposed := item("Gifted", attic, uuid.Nil, 50)
			require.NoError(t, f.client.Entity.UpdateOneID(disposed).SetGarageDispositionKind("gift").
				SetGarageDispositionPrecision("unknown").Exec(repo.FixtureCtx(ctx)))
			legacyDate := item("Legacy sale sentinel", attic, uuid.Nil, 1)
			require.NoError(t, f.client.Entity.UpdateOneID(legacyDate).SetSoldDate(time.Time{}).Exec(repo.FixtureCtx(ctx)))

			legacyLocation := location("Legacy location", uuid.Nil)
			require.NoError(t, f.client.Entity.UpdateOneID(legacyLocation).SetParentID(box).Exec(repo.FixtureCtx(ctx)))
			item("Stored in legacy location", legacyLocation, uuid.Nil, 5)

			foreign, err := entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Foreign item", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(foreign.ID).SetGroupID(other.ID).SetParentID(attic).SetPurchasePrice(1000).Exec(repo.FixtureCtx(ctx)))
			_, err = entities.GetOneByGroup(ctx, other.ID, attic)
			require.Error(t, err)

			value(attic, 75)
			value(basement, 51)
			value(shelf, 20)
			value(empty, 0)
			value(box, 89)
			value(remote, 72)
			value(inherited, 30)
			value(free, 0)
			value(archived, 7)

			// The counts and the collection's total cover the same items.
			tree, err := entities.Tree(ctx, group.ID, repo.TreeQuery{WithItems: true})
			require.NoError(t, err)
			require.Len(t, tree, 2)
			require.Equal(t, 8, *tree[0].ContainedItemCount)
			require.Equal(t, 2, *tree[1].ContainedItemCount)
			stats, err := f.repos.Groups.StatsGroup(ctx, group.ID)
			require.NoError(t, err)
			require.Equal(t, 10, stats.TotalItems)
			require.InDelta(t, 75+51, stats.TotalItemPrice, 0.000001)

			// Legacy location and item cycles must terminate without multiplying values.
			require.NoError(t, f.client.Entity.UpdateOneID(attic).SetParentID(drawer).Exec(repo.FixtureCtx(ctx)))
			value(attic, 75)
			require.NoError(t, f.client.Entity.UpdateOneID(attic).ClearParent().Exec(repo.FixtureCtx(ctx)))

			moved, err := entities.GetOneByGroup(ctx, group.ID, shelf)
			require.NoError(t, err)
			update, err := moved.AsUpdate()
			require.NoError(t, err)
			update.ParentID = basement
			updated, err := entities.UpdateByGroup(ctx, group.ID, update)
			require.NoError(t, err)
			require.NotNil(t, updated.TotalPrice)
			require.InDelta(t, 20, *updated.TotalPrice, 0.000001)
			value(attic, 55)
			value(basement, 71)

			require.NoError(t, f.client.Entity.UpdateOneID(box).SetParentID(overrideIn).Exec(repo.FixtureCtx(ctx)))
			value(box, 89)
		})
	}
}
