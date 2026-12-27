package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageWheelComponentIntegrity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, car := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			tire := wheelFixture(t, f, sc, "Mileage correction tire", garage.WheelSpec{Kind: garage.TireKind, Size: "Original size"},
				&repo.WheelStartingDistance{Value: "100", Unit: "mi"})
			component, err := f.repos.Garage.Component(sc, sc.GID, tire.ItemID)
			require.NoError(t, err)
			_, err = g.SaveComponent(sc, tire.ItemID, repo.ComponentInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "correct-component-distance", ExpectedRevision: component.Revision},
				Kind:           component.Kind, Origin: component.Origin, Confidence: component.Confidence, Source: component.Source,
				PriorUsage: []repo.ComponentPriorUsage{{Measure: "distance", Dimension: garage.Distance, Value: "200", Unit: "mi"}},
			}, usageTestNow)
			require.NoError(t, err)
			changes := repo.WheelItemInput{ServiceCommand: repo.ServiceCommand{RequestKey: "old-wheel-size", ExpectedRevision: tire.Revision},
				WheelSpec: tire.WheelSpec, StartingDistance: tire.StartingDistance}
			changes.Size = "New size"
			_, err = g.SaveWheelItem(sc, tire.ItemID, changes, usageTestNow)
			require.ErrorIs(t, err, repo.ErrServiceRevision)
			fresh, err := g.WheelItem(sc, tire.ItemID)
			require.NoError(t, err)
			require.Equal(t, "200", fresh.StartingDistance.Value)
			changes.RequestKey, changes.ExpectedRevision, changes.StartingDistance = "fresh-size", fresh.Revision, nil
			saved, err := g.SaveWheelItem(sc, tire.ItemID, changes, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, "200", saved.StartingDistance.Value)
			checkRetiredAutomaticWheelRole(t, f, sc, car.ID, tire.ItemID)
		})
	}
}

func checkRetiredAutomaticWheelRole(t *testing.T, f garageFixture, sc Context, host, tire uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	original := saveWheelFit(t, f, sc, wheelFit(tire, host, "front_left", "2025-02-01", 1))
	require.Len(t, original.Changes, 1)
	require.NotNil(t, original.Changes[0].RoleID)
	roleID := *original.Changes[0].RoleID
	saveWheelFit(t, f, sc, wheelRemove(original.Changes[0], "2025-02-02", 1))
	roles, err := g.EquipmentRoles(sc, host)
	require.NoError(t, err)
	require.Len(t, roles, 1)
	require.Equal(t, roleID, roles[0].ID)
	role := roles[0]
	retired, err := g.SaveEquipmentRole(sc, host, roleID, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "retire-wheel-role", ExpectedRevision: role.Revision},
		Name:           role.Name, Component: role.Component, Position: role.Position, Retired: true,
	}, usageTestNow)
	require.NoError(t, err)
	require.True(t, retired.Retired)
	refitted := saveWheelFit(t, f, sc, wheelFit(tire, host, "front_left", "2025-02-03", 1))
	require.Equal(t, &roleID, refitted.Changes[0].RoleID)
	roles, err = g.EquipmentRoles(sc, host)
	require.NoError(t, err)
	require.Len(t, roles, 1)
	require.False(t, roles[0].Retired)
	require.Greater(t, roles[0].Revision, retired.Revision)
}
