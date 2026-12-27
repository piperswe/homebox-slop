package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEntityTypeColorUpgrade(t *testing.T) {
	const previousVersion = 20261231000025
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var typeID uuid.UUID
			const icon = "archive-outline"
			const name = "Legacy location type"
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), previousVersion, func(old garageFixture) {
				sc, _ = usageFixture(t, old)
				typ, err := old.repos.EntityTypes.Create(sc, sc.GID, repo.EntityTypeCreate{
					Name: name, IsLocation: true, Icon: new(icon),
				})
				require.NoError(t, err)
				typeID = typ.ID
			})
			types, err := f.repos.EntityTypes.GetAll(sc, sc.GID)
			require.NoError(t, err)
			var found *repo.EntityTypeSummary
			for i := range types {
				if types[i].ID == typeID {
					found = &types[i]
					break
				}
			}
			require.NotNil(t, found)
			require.Equal(t, name, found.Name)
			require.True(t, found.IsLocation)
			require.NotNil(t, found.Icon)
			require.Equal(t, icon, *found.Icon)
			require.Nil(t, found.Color)

			updated, err := f.repos.EntityTypes.Update(sc, sc.GID, repo.EntityTypeUpdate{
				ID: typeID, Name: name, IsLocation: true, Icon: new(icon), Color: new("#123456"),
			})
			require.NoError(t, err)
			require.NotNil(t, updated.Color)
			require.Equal(t, "#123456", *updated.Color)
		})
	}
}
