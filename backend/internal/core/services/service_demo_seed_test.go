package services

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestDemoSeedTransactionDatabaseParity(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			const email = "demo@example.test"
			const password = "fixture long demo password"
			demo, err := f.svc.User.RegisterDemoUser(ctx, email, password)
			require.NoError(t, err)
			other, err := f.svc.User.RegisterUser(ctx, UserRegistration{
				Email: "other@example.test", Name: "Other group", Password: password,
			})
			require.NoError(t, err)
			require.NoError(t, f.client.UserGroup.Create().SetGroupID(other.DefaultGroupID).SetUserID(demo.ID).Exec(ctx))
			require.NoError(t, f.repos.Users.UpdateDefaultGroup(ctx, demo.ID, other.DefaultGroupID))

			gid := demo.DefaultGroupID
			fixtureFailure := errors.New("abort demo seed")
			err = f.repos.RunDemoSeed(ctx, demo.ID, email, func(work *repo.InventoryCSVTransaction, group uuid.UUID) error {
				require.Equal(t, gid, group)
				_, err := work.Create(ctx, group, repo.EntityCreate{Name: "Rolled-back item", Quantity: 1})
				require.NoError(t, err)
				return fixtureFailure
			})
			require.ErrorIs(t, err, fixtureFailure)
			committed, err := f.client.Entity.Query().Where(entity.Name("Rolled-back item")).Exist(ctx)
			require.NoError(t, err)
			require.False(t, committed)

			const sheet = "HB.name,HB.manufacturer,HB.model_number,HB.quantity\nEdited fixture,Maker,Existing,\nNew fixture,Maker,New,3\n"
			existing, err := f.repos.Entities.Create(ctx, gid, repo.EntityCreate{Name: "Renamed historical fixture", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(existing.ID).SetManufacturer("Maker").SetModelNumber("Existing").Exec(repo.FixtureCtx(ctx)))

			extra, err := f.repos.Groups.GroupCreate(ctx, "Additional owned group", demo.ID)
			require.NoError(t, err)
			require.NotEqual(t, gid, extra.ID)
			seed := func() error {
				return f.svc.Entities.SeedDemoInventory(ctx, demo.ID, email, strings.NewReader(sheet))
			}
			require.NoError(t, seed())
			reintroduced, err := f.client.Entity.Query().Where(entity.Name("Edited fixture")).Exist(ctx)
			require.NoError(t, err)
			require.False(t, reintroduced)
			created, err := f.client.Entity.Query().Where(entity.Name("New fixture")).Only(ctx)
			require.NoError(t, err)
			require.InDelta(t, 3, created.Quantity, 0.000001)
			stored, err := f.repos.Entities.GetOneByGroup(ctx, gid, created.ID)
			require.NoError(t, err)
			require.Equal(t, created.ID, stored.ID)
			require.NoError(t, f.client.Entity.DeleteOneID(created.ID).Exec(repo.FixtureCtx(ctx)))
			require.NoError(t, seed())
			committed, err = f.client.Entity.Query().Where(entity.Name("New fixture")).Exist(ctx)
			require.NoError(t, err)
			require.False(t, committed)
		})
	}
}
