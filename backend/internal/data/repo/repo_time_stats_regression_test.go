package repo

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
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
	require.NoError(t, tClient.Entity.UpdateOneID(normalized.ID).SetPurchaseDate(date).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(legacy.ID).SetPurchaseDate(date.Add(6*time.Hour)).SetWarrantyExpires(time.Time{}).Exec(FixtureCtx(ctx)))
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

// Custom SQLite connection strings may omit _time_format=sqlite, causing the
// driver to store its default Go time.String timestamps. Old and new formats
// can coexist after changing that option; neither should disappear from stats.
func TestStatsSQLiteDefaultTimeFormat(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	client, err := ent.Open("sqlite3", "file:"+filepath.Join(root, "stats.db")+"?_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))
	repos := New(client, nil, config.Storage{ConnString: "file://" + root}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	g, err := repos.Groups.GroupCreate(ctx, "Default time format", uuid.Nil)
	require.NoError(t, err)
	typ, err := repos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	start := time.Date(2025, 4, 3, 12, 0, 0, 0, time.FixedZone("request", -6*3600))
	end := start.Add(time.Hour)
	now := time.Now()
	for i, row := range []struct {
		at       time.Time
		price    float64
		warranty time.Time
	}{
		{start.Add(-time.Minute), 10, now.Add(-time.Hour)},
		{start, 20, now.Add(time.Hour)},
		{end.Add(-time.Minute), 30, now.Add(time.Hour)},
		{end, 40, now.Add(-time.Hour)},
	} {
		item, err := repos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Default time format fixture", EntityTypeID: typ.ID})
		require.NoError(t, err)
		offset := time.FixedZone("fixture", (2-i*3)*3600)
		var persistedTime, persistedWarranty any = row.at.In(offset), row.warranty.In(offset)
		if i == 2 {
			// A row from the SQLite-compatible formatting configuration.
			persistedTime, persistedWarranty = row.at.In(offset).Format(time.RFC3339Nano), row.warranty.In(offset).Format(time.RFC3339Nano)
		}
		_, err = client.Sql().ExecContext(ctx, "UPDATE entities SET created_at=$1, purchase_price=$2, warranty_expires=$3 WHERE id=$4", persistedTime, row.price, persistedWarranty, item.ID)
		require.NoError(t, err)
		if i == 0 {
			var raw string
			require.NoError(t, client.Sql().QueryRowContext(ctx, "SELECT CAST(created_at AS TEXT) FROM entities WHERE id=$1", item.ID).Scan(&raw))
			require.Contains(t, raw, " +0200 fixture", "exercise a real Go-driver timestamp, not a canonical SQLite timestamp")
		}
	}
	stats, err := repos.Groups.StatsPurchasePrice(ctx, g.ID, start, end)
	require.NoError(t, err)
	require.InDelta(t, 10.0, stats.PriceAtStart, 0.000001)
	require.InDelta(t, 60.0, stats.PriceAtEnd, 0.000001)
	require.Len(t, stats.Entries, 2)
	require.InDelta(t, 20.0, stats.Entries[0].Value, 0.000001)
	require.InDelta(t, 30.0, stats.Entries[1].Value, 0.000001)
	require.True(t, stats.Entries[0].Date.Equal(start))
	require.True(t, stats.Entries[1].Date.Equal(end.Add(-time.Minute)))
	// The merged active-inventory projection must exclude a disposed vehicle
	// even when it is not archived and carries a valid warranty and value.
	disposed, err := repos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Disposed vehicle", EntityTypeID: typ.ID})
	require.NoError(t, err)
	kind, _ := garage.Definitions().Kind("motorcycle")
	caps := kind.Defaults
	require.NoError(t, client.VehicleProfile.Create().SetEntityID(disposed.ID).SetKind(kind.Key).
		SetDefinitionVersion(kind.Version).SetRevision(1).
		SetIdentifierFormat(caps.IdentifierFormat).SetWheelLayout(caps.WheelLayout).
		SetPropulsion(caps.Propulsion).SetFinalDrive(caps.FinalDrive).
		SetSuspension(caps.Suspension).SetBattery(caps.Battery).
		SetRegistration(caps.Registration).SetDistanceUnit(caps.DistanceUnit).
		SetRidingHours(caps.RidingHours).Exec(FixtureCtx(ctx)))
	require.NoError(t, client.Entity.UpdateOneID(disposed.ID).
		SetGarageDispositionKind(string(garage.DispositionGift)).SetGarageDispositionPrecision(string(garage.DispositionUndated)).
		SetEstimatedMarketValue(25000).SetWarrantyExpires(now.Add(time.Hour)).Exec(FixtureCtx(ctx)))
	// Add an active future warranty whose local textual timestamp is much
	// earlier than UTC; lexical comparisons would misclassify this instant.
	active, err := repos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Active offset warranty", EntityTypeID: typ.ID})
	require.NoError(t, err)
	_, err = client.Sql().ExecContext(ctx, "UPDATE entities SET warranty_expires=$1 WHERE id=$2", now.Add(time.Hour).In(time.FixedZone("west", -12*3600)), active.ID)
	require.NoError(t, err)
	groupStats, err := repos.Groups.StatsGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, 5, groupStats.TotalItems)
	require.InDelta(t, 100.0, groupStats.TotalItemPrice, 0.000001)
	require.Equal(t, 3, groupStats.TotalWithWarranty)

	// A separate single-item group ensures misclassified future and expired
	// rows cannot coincidentally cancel each other out in a total.
	single, err := repos.Groups.GroupCreate(ctx, "Single offset warranty", uuid.Nil)
	require.NoError(t, err)
	singleType, err := repos.EntityTypes.GetDefault(ctx, single.ID, false)
	require.NoError(t, err)
	future, err := repos.Entities.Create(ctx, single.ID, EntityCreate{Name: "Only future warranty", EntityTypeID: singleType.ID})
	require.NoError(t, err)
	_, err = client.Sql().ExecContext(ctx, "UPDATE entities SET warranty_expires=$1 WHERE id=$2", now.Add(time.Hour).In(time.FixedZone("west", -12*3600)), future.ID)
	require.NoError(t, err)
	one, err := repos.Groups.StatsGroup(ctx, single.ID)
	require.NoError(t, err)
	require.Equal(t, 1, one.TotalWithWarranty)
}
