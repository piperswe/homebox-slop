package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestEffectiveLocationInventoryReports(t *testing.T) {
	ctx := context.Background()
	f := newLocationFixture(t, "location-statistics")
	tag, err := tRepos.Tags.Create(ctx, f.gid, TagCreate{Name: "Report fixture"})
	require.NoError(t, err)
	create := func(name string, parent, override uuid.UUID, value float64, archived bool) EntityOut {
		t.Helper()
		item, err := tRepos.Entities.Create(ctx, f.gid, EntityCreate{
			Name: name, EntityTypeID: f.itemType, ParentID: parent, LocationID: override, Quantity: 2,
			TagIDs: []uuid.UUID{tag.ID},
		})
		require.NoError(t, err)
		update, err := item.AsUpdate()
		require.NoError(t, err)
		update.PurchasePrice = value
		update.Archived = archived
		item, err = tRepos.Entities.UpdateByGroup(ctx, f.gid, update)
		require.NoError(t, err)
		return item
	}
	box := create("Z Box", f.attic.ID, uuid.Nil, 10, false)
	inner := create("A Inner", box.ID, f.basement.ID, 15, false)
	child := create("Y Cable", inner.ID, uuid.Nil, 25, false)
	_ = create("Archived", f.basement.ID, uuid.Nil, 1000, true)

	stats, err := tRepos.Groups.StatsLocationsByPurchasePrice(ctx, f.gid)
	require.NoError(t, err)
	values := map[uuid.UUID]float64{}
	for _, s := range stats {
		values[s.ID] = s.Total
	}
	require.Equal(t, map[uuid.UUID]float64{f.attic.ID: 35, f.basement.ID: 15}, values)
	tags, err := tRepos.Groups.StatsTagsByPurchasePrice(ctx, f.gid)
	require.NoError(t, err)
	require.Len(t, tags, 1)
	require.InDelta(t, 50.0, tags[0].Total, 0.000001)
	overTime, err := tRepos.Groups.StatsPurchasePrice(ctx, f.gid, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, overTime.Entries, 3)
	for _, entry := range overTime.Entries {
		require.NotEmpty(t, entry.Name)
	}
	containers, err := tRepos.Entities.GetAllContainers(ctx, f.gid, ContainerQuery{})
	require.NoError(t, err)
	counts := map[uuid.UUID]float64{}
	for _, s := range containers {
		counts[s.ID] = s.ItemCount
	}
	require.Equal(t, map[uuid.UUID]float64{f.attic.ID: 4, f.basement.ID: 2}, counts)
	for _, loc := range []uuid.UUID{f.attic.ID, f.basement.ID} {
		count, err := tRepos.Entities.GetItemCountByGroup(ctx, f.gid, loc)
		require.NoError(t, err)
		require.InDelta(t, counts[loc], count, 0.000001)
	}
	filtered, err := tRepos.Entities.QueryByGroup(ctx, f.gid, EntityQuery{ParentIDs: []uuid.UUID{f.attic.ID}, Page: -1, PageSize: -1})
	require.NoError(t, err)
	require.Len(t, filtered.Items, 2)
	require.ElementsMatch(t, []uuid.UUID{box.ID, child.ID}, []uuid.UUID{filtered.Items[0].ID, filtered.Items[1].ID})
	for _, direction := range []string{"asc", "desc"} {
		var got []uuid.UUID
		for page := 1; page <= 3; page++ {
			result, err := tRepos.Entities.QueryByGroup(ctx, f.gid, EntityQuery{Page: page, PageSize: 1, OrderBy: "location", OrderDirection: direction})
			require.NoError(t, err)
			require.Len(t, result.Items, 1)
			got = append(got, result.Items[0].ID)
		}
		if direction == "asc" {
			require.Equal(t, []uuid.UUID{child.ID, box.ID, inner.ID}, got)
		} else {
			require.Equal(t, []uuid.UUID{inner.ID, child.ID, box.ID}, got)
		}
	}
}
