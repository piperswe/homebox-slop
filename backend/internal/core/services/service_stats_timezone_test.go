package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestStatsBoundariesIgnorePostgresSessionTimeZone(t *testing.T) {
	f := newGarageFixture(t, config.DriverPostgres, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx := t.Context()
	db := f.client.Sql()
	db.SetMaxOpenConns(1)
	g, err := f.repos.Groups.GroupCreate(ctx, "Statistics timezone fixture", uuid.Nil)
	require.NoError(t, err)
	typ, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	start := time.Date(2025, 4, 3, 12, 0, 0, 0, time.FixedZone("request offset", -6*3600))
	end := start.Add(time.Hour)
	now := time.Now()
	for _, row := range []struct {
		at       time.Time
		price    float64
		warranty time.Time
	}{
		{start.Add(-time.Minute), 10, now.Add(-time.Hour)},
		{start, 20, now.Add(time.Hour)},
		{end.Add(-time.Minute), 30, now.Add(-time.Hour)},
		{end, 40, now.Add(time.Hour)},
	} {
		item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Statistics fixture item", EntityTypeID: typ.ID})
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "UPDATE entities SET created_at=$1, purchase_price=$2, warranty_expires=$3 WHERE id=$4", row.at, row.price, row.warranty, item.ID)
		require.NoError(t, err)
	}

	for _, zone := range []string{"Pacific/Auckland", "America/Los_Angeles"} {
		t.Run(zone, func(t *testing.T) {
			var active string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT set_config('TimeZone', $1, false)", zone).Scan(&active))
			require.Equal(t, zone, active)
			stats, err := f.repos.Groups.StatsPurchasePrice(ctx, g.ID, start, end)
			require.NoError(t, err)
			require.InDelta(t, 10.0, stats.PriceAtStart, 0.000001)
			require.InDelta(t, 60.0, stats.PriceAtEnd, 0.000001)
			require.Len(t, stats.Entries, 2)
			require.InDelta(t, 20.0, stats.Entries[0].Value, 0.000001)
			require.InDelta(t, 30.0, stats.Entries[1].Value, 0.000001)
			groupStats, err := f.repos.Groups.StatsGroup(ctx, g.ID)
			require.NoError(t, err)
			require.Equal(t, 2, groupStats.TotalWithWarranty)
		})
	}
}

func TestLegacyDateCleanupInPostgresSessionTimeZone(t *testing.T) {
	f := newGarageFixture(t, config.DriverPostgres, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx := t.Context()
	db := f.client.Sql()
	db.SetMaxOpenConns(1)
	_, err := db.ExecContext(ctx, "SET TIME ZONE 'America/Los_Angeles'")
	require.NoError(t, err)
	g, err := f.repos.Groups.GroupCreate(ctx, "Date cleanup fixture", uuid.Nil)
	require.NoError(t, err)
	typ, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	makeItem := func(name string) repo.EntityOut {
		t.Helper()
		item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: name, EntityTypeID: typ.ID})
		require.NoError(t, err)
		return item
	}
	clean, canonical, legacy := makeItem("No dates"), makeItem("Canonical"), makeItem("Legacy")
	day := time.Date(2025, 4, 3, 0, 0, 0, 0, time.UTC)
	require.NoError(t, f.client.Entity.UpdateOneID(canonical.ID).SetPurchaseDate(day).Exec(repo.FixtureCtx(ctx)))
	require.NoError(t, f.client.Entity.UpdateOneID(legacy.ID).SetPurchaseDate(day.Add(6*time.Hour)).SetWarrantyExpires(time.Time{}).Exec(repo.FixtureCtx(ctx)))
	cleanBefore, err := f.client.Entity.Get(ctx, clean.ID)
	require.NoError(t, err)
	canonicalBefore, err := f.client.Entity.Get(ctx, canonical.ID)
	require.NoError(t, err)
	count, err := f.repos.Entities.ZeroOutTimeFields(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	cleanAfter, err := f.client.Entity.Get(ctx, clean.ID)
	require.NoError(t, err)
	canonicalAfter, err := f.client.Entity.Get(ctx, canonical.ID)
	require.NoError(t, err)
	require.True(t, cleanAfter.UpdatedAt.Equal(cleanBefore.UpdatedAt))
	require.True(t, canonicalAfter.UpdatedAt.Equal(canonicalBefore.UpdatedAt))
	legacyAfter, err := f.client.Entity.Get(ctx, legacy.ID)
	require.NoError(t, err)
	require.True(t, day.Equal(legacyAfter.PurchaseDate))
	var cleared bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT warranty_expires IS NULL FROM entities WHERE id=$1", legacy.ID).Scan(&cleared))
	require.True(t, cleared)
	count, err = f.repos.Entities.ZeroOutTimeFields(ctx, g.ID)
	require.NoError(t, err)
	require.Zero(t, count)
}

// The HTTP and MCP report share this half-open bounds parser. Exercise the
// resulting real SQL on both engines, including PostgreSQL session time zones.
func TestStatisticsCalendarDateRangeDatabaseBoundaries(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			db := f.client.Sql()
			if driver == config.DriverPostgres {
				db.SetMaxOpenConns(1)
				_, err := db.ExecContext(ctx, "SET TIME ZONE 'America/Los_Angeles'")
				require.NoError(t, err)
			}
			g, err := f.repos.Groups.GroupCreate(ctx, "Calendar statistics fixture", uuid.Nil)
			require.NoError(t, err)
			typ, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, false)
			require.NoError(t, err)
			start, end, err := repo.PurchasePriceRange("2026-03-31", "2026-03-31", time.Now(), false)
			require.NoError(t, err)
			for _, row := range []struct {
				at    time.Time
				price float64
			}{
				{start.Add(-time.Hour), 10},
				{start, 20},
				{end.Add(-time.Hour), 30},
				{end, 40},
			} {
				item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Calendar statistics fixture item", EntityTypeID: typ.ID})
				require.NoError(t, err)
				// The SQLite-compatible driver format stores UTC wall-clock
				// timestamps without offsets. PostgreSQL uses typed instants.
				at := row.at.UTC()
				if driver == config.DriverPostgres {
					at = at.In(time.FixedZone("fixture", -6*3600))
				}
				_, err = db.ExecContext(ctx, "UPDATE entities SET created_at=$1, purchase_price=$2 WHERE id=$3", at, row.price, item.ID)
				require.NoError(t, err)
			}
			stats, err := f.repos.Groups.StatsPurchasePrice(ctx, g.ID, start, end)
			require.NoError(t, err)
			require.InDelta(t, 10.0, stats.PriceAtStart, 1e-9)
			require.InDelta(t, 60.0, stats.PriceAtEnd, 1e-9)
			require.Len(t, stats.Entries, 2)
			require.InDelta(t, 20.0, stats.Entries[0].Value, 1e-9)
			require.InDelta(t, 30.0, stats.Entries[1].Value, 1e-9)
		})
	}
}
