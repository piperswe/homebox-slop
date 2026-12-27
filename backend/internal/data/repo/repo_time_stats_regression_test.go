package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestZeroOutTimeFieldsOnlyUpdatesNoncanonicalDates(t *testing.T) {
	ctx := context.Background()
	f := newLocationFixture(t, "time-cleanup")
	makeItem := func(name string) EntityOut {
		t.Helper()
		item, err := tRepos.Entities.Create(ctx, f.gid, EntityCreate{
			Name: name, ParentID: f.attic.ID, EntityTypeID: f.itemType,
		})
		require.NoError(t, err)
		return item
	}
	clean := makeItem("No dates")
	normalized := makeItem("Already normalized")
	legacy := makeItem("Legacy date")
	date := time.Date(2025, 4, 3, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tClient.Entity.UpdateOneID(normalized.ID).SetPurchaseDate(date).Exec(ctx))
	require.NoError(t, tClient.Entity.UpdateOneID(legacy.ID).SetPurchaseDate(date.Add(6*time.Hour)).SetWarrantyExpires(time.Time{}).Exec(ctx))
	before, err := tClient.Entity.Get(ctx, clean.ID)
	require.NoError(t, err)
	count, err := tRepos.Entities.ZeroOutTimeFields(ctx, f.gid)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	after, err := tClient.Entity.Get(ctx, clean.ID)
	require.NoError(t, err)
	require.True(t, after.UpdatedAt.Equal(before.UpdatedAt))
	row, err := tClient.Entity.Get(ctx, legacy.ID)
	require.NoError(t, err)
	require.True(t, row.PurchaseDate.Equal(date))
	require.True(t, row.WarrantyExpires.IsZero())
	count, err = tRepos.Entities.ZeroOutTimeFields(ctx, f.gid)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestStatsPurchasePriceOffsetBoundaries(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "timezone stats", uuid.Nil)
	require.NoError(t, err)
	itemType, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	start := time.Date(2025, 4, 3, 12, 0, 0, 0, time.FixedZone("west", -6*3600))
	end := start.Add(time.Hour)
	for i, fixture := range []struct {
		when  time.Time
		value float64
	}{
		{start.Add(-time.Minute), 10},
		{start, 20},
		{end.Add(-time.Minute), 30},
		{end, 40},
	} {
		item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Boundary fixture", EntityTypeID: itemType.ID})
		require.NoError(t, err)
		_, err = tClient.Sql().ExecContext(ctx, "UPDATE entities SET created_at=$1, purchase_price=$2 WHERE id=$3", fixture.when.In(time.FixedZone("fixture offset", (2-i*3)*3600)), fixture.value, item.ID)
		require.NoError(t, err, i)
	}
	stats, err := tRepos.Groups.StatsPurchasePrice(ctx, g.ID, start, end)
	require.NoError(t, err)
	require.InDelta(t, 10.0, stats.PriceAtStart, 0.000001)
	require.InDelta(t, 60.0, stats.PriceAtEnd, 0.000001)
	require.Len(t, stats.Entries, 2)
	require.InDelta(t, 20.0, stats.Entries[0].Value, 0.000001)
	require.InDelta(t, 30.0, stats.Entries[1].Value, 0.000001)
}
