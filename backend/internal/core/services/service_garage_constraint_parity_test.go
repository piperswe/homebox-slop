package services

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponentpriorusage"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Run the same real ORM writes against both schema creation paths. A database
// created by Ent should enforce these invariants just like Goose production
// migrations, not only after an application-level validation check.
func checkGarageConstraintParity(t *testing.T, test func(*testing.T, *ent.Client)) {
	t.Helper()
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect+"/goose", func(t *testing.T) {
			test(t, newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0).client)
		})
		t.Run(dialect+"/ent", func(t *testing.T) {
			ctx := context.Background()
			driver, dsn := config.DriverSqlite3, "file:"+filepath.Join(t.TempDir(), "schema.db")+"?_fk=1&_time_format=sqlite"
			if dialect == config.DriverPostgres {
				pgDSN := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
				if pgDSN == "" {
					t.Skip("set HOMEBOX_TEST_GARAGE_POSTGRES_DSN to a disposable PostgreSQL server with CREATEDB")
				}
				driver = "pgx"
				admin, err := sql.Open(driver, pgDSN)
				require.NoError(t, err)
				t.Cleanup(func() { _ = admin.Close() })
				database := "garage_parity_" + strings.ReplaceAll(uuid.NewString(), "-", "")
				_, err = admin.ExecContext(ctx, "CREATE DATABASE "+database)
				require.NoError(t, err)
				t.Cleanup(func() { _, err := admin.ExecContext(ctx, "DROP DATABASE "+database); assert.NoError(t, err) })
				parsed, err := url.Parse(pgDSN)
				require.NoError(t, err)
				parsed.Path = "/" + database
				dsn = parsed.String()
			}
			db, err := sql.Open(driver, dsn)
			require.NoError(t, err)
			client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect, db)))
			t.Cleanup(func() { assert.NoError(t, client.Close()) })
			require.NoError(t, client.Schema.Create(ctx))
			test(t, client)
		})
	}
}

func garageConstraintItems(t *testing.T, c *ent.Client) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	group, err := c.Group.Create().SetName("Constraint fixture collection").Save(ctx)
	require.NoError(t, err)
	ty, err := c.EntityType.Create().SetGroupID(group.ID).SetName("Fixture part type").Save(ctx)
	require.NoError(t, err)
	host, err := c.Entity.Create().SetGroupID(group.ID).SetEntityTypeID(ty.ID).SetAssetID(1).SetName("Fixture host").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	part, err := c.Entity.Create().SetGroupID(group.ID).SetEntityTypeID(ty.ID).SetAssetID(2).SetName("Fixture component").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	return group.ID, host.ID, part.ID
}

func TestGarageComponentPriorUsageCascadesWithComponent(t *testing.T) {
	checkGarageConstraintParity(t, func(t *testing.T, c *ent.Client) {
		ctx := context.Background()
		_, host, part := garageConstraintItems(t, c)
		component, err := c.GarageComponent.Create().SetPartID(part).Save(ctx)
		require.NoError(t, err)
		other, err := c.GarageComponent.Create().SetPartID(host).Save(ctx)
		require.NoError(t, err)
		prior := func(id uuid.UUID) *ent.GarageComponentPriorUsageCreate {
			return c.GarageComponentPriorUsage.Create().SetComponentID(id).SetMeasure("odometer").SetDimension(garagecomponentpriorusage.DimensionDistance).SetRawValue("12").SetRawUnit("mi")
		}
		usage, err := prior(component.ID).Save(ctx)
		require.NoError(t, err)
		unaffected, err := prior(other.ID).Save(ctx)
		require.NoError(t, err)
		require.NoError(t, c.GarageComponent.DeleteOneID(component.ID).Exec(ctx))
		_, err = c.GarageComponentPriorUsage.Get(ctx, usage.ID)
		require.True(t, ent.IsNotFound(err), "expected cascading deletion, got %v", err)
		_, err = c.GarageComponentPriorUsage.Get(ctx, unaffected.ID)
		require.NoError(t, err)
	})
}

func TestGarageComponentPartIsUnique(t *testing.T) {
	checkGarageConstraintParity(t, func(t *testing.T, c *ent.Client) {
		ctx := context.Background()
		_, host, part := garageConstraintItems(t, c)
		_, err := c.GarageComponent.Create().SetPartID(part).Save(ctx)
		require.NoError(t, err)
		_, err = c.GarageComponent.Create().SetPartID(part).Save(ctx)
		require.True(t, ent.IsConstraintError(err), "duplicate component for part should violate uniqueness: %v", err)
		_, err = c.GarageComponent.Create().SetPartID(host).Save(ctx)
		require.NoError(t, err)
	})
}

func TestGarageExpensePurchaseItemIsUnique(t *testing.T) {
	checkGarageConstraintParity(t, func(t *testing.T, c *ent.Client) {
		ctx := context.Background()
		gid, host, part := garageConstraintItems(t, c)
		expense := func() *ent.GarageExpenseCreate {
			return c.GarageExpense.Create().SetGroupID(gid).SetEntityID(host).SetDate("2026-01-01").SetCategory("other").SetKind("expense").SetTitle("Synthetic purchase").SetCurrency("usd")
		}
		first, err := expense().SetPurchaseItemID(part).Save(ctx)
		require.NoError(t, err)
		_, err = expense().SetPurchaseItemID(part).Save(ctx)
		require.True(t, ent.IsConstraintError(err), "duplicate purchase item should violate uniqueness: %v", err)
		// A missing purchase item is not a shared sentinel; multiple ordinary
		// expenses remain legal, and a deleted purchased item releases the link.
		_, err = expense().Save(ctx)
		require.NoError(t, err)
		_, err = expense().Save(ctx)
		require.NoError(t, err)
		require.NoError(t, c.Entity.DeleteOneID(part).Exec(ctx))
		old, err := c.GarageExpense.Get(ctx, first.ID)
		require.NoError(t, err)
		require.Nil(t, old.PurchaseItemID)
	})
}
