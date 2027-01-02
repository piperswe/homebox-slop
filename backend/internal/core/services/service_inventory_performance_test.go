package services

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestInventoryReadProjections(t *testing.T) {
	ctx := context.Background()
	const roomName = "Inventory projection room"
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			fixture := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			fixture = fixture.restart()
			group, err := fixture.repos.Groups.GroupCreate(ctx, "Inventory projections", uuid.Nil)
			require.NoError(t, err)
			r := fixture.repos.Entities
			room, err := r.CreateContainer(ctx, group.ID, repo.EntityCreate{Name: roomName, Quantity: 1})
			require.NoError(t, err)
			first, err := r.Create(ctx, group.ID, repo.EntityCreate{Name: "Box 10", Quantity: 1, ParentID: room.ID})
			require.NoError(t, err)
			second, err := r.Create(ctx, group.ID, repo.EntityCreate{Name: "Box 2", Quantity: 1, ParentID: room.ID})
			require.NoError(t, err)

			require.NoError(t, fixture.client.Entity.UpdateOneID(first.ID).SetPurchasePrice(10).Exec(repo.FixtureCtx(ctx)))
			require.NoError(t, fixture.client.Entity.UpdateOneID(second.ID).SetPurchasePrice(2).Exec(repo.FixtureCtx(ctx)))

			locations, err := r.QueryByGroup(ctx, group.ID, repo.EntityQuery{IsLocation: new(true), Page: 1, PageSize: 10})
			require.NoError(t, err)
			require.Len(t, locations.Items, 1)
			require.Equal(t, room.ID, locations.Items[0].ID)
			require.InDelta(t, 2, locations.Items[0].ItemCount, 0)
			require.Equal(t, new(2), locations.Items[0].ContainedItemCount)

			q := repo.EntityQuery{Page: 1, PageSize: 1, ParentIDs: []uuid.UUID{room.ID}}
			list, err := r.QueryByGroupWithValue(ctx, group.ID, q)
			require.NoError(t, err)
			require.Equal(t, 2, list.Total)
			require.InDelta(t, 12, list.TotalPrice, 0)
			require.True(t, list.TotalPriceKnown)
			require.Len(t, list.Items, 1)
			require.Equal(t, second.ID, list.Items[0].ID)

			q.Page = 3
			list, err = r.QueryByGroupWithValue(ctx, group.ID, q)
			require.NoError(t, err)
			require.Empty(t, list.Items)
			require.InDelta(t, 12, list.TotalPrice, 0)

			counts, err := r.CountEntityNames(ctx, group.ID, repo.EntityQuery{NameBefore: "Box 10"})
			require.NoError(t, err)
			require.Equal(t, repo.EntityNameCounts{Total: 2, Before: 1}, counts)
			picker, err := r.MaintenancePickerPage(ctx, group.ID, repo.EntityQuery{Page: 1, PageSize: 10})
			require.NoError(t, err)
			require.Equal(t, []repo.EntityPickerItem{
				{ID: second.ID, Name: "Box 2", Place: roomName, AssetID: second.AssetID.String()},
				{ID: first.ID, Name: "Box 10", Place: roomName, AssetID: first.AssetID.String()},
			}, picker.Items)

			require.NoError(t, fixture.client.Entity.UpdateOneID(first.ID).SetName("Box 1").Exec(repo.FixtureCtx(ctx)))
			picker, err = r.MaintenancePickerPage(ctx, group.ID, repo.EntityQuery{Page: 1, PageSize: 10})
			require.NoError(t, err)
			require.Equal(t, first.ID, picker.Items[0].ID)

			empty, err := r.QueryByGroup(ctx, group.ID, repo.EntityQuery{Search: "missing", Page: 2, PageSize: 25})
			require.NoError(t, err)
			require.Equal(t, repo.PaginationResult[repo.EntitySummary]{Page: 2, PageSize: 25, Items: []repo.EntitySummary{}}, empty)
		})
	}
}
