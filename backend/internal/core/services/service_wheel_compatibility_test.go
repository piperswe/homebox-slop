package services

import (
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestWheelCompatibilityWarningsUsePhysicalSlot(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, host := usageFixture(t, f)
			registerWheelVehicle(t, f, sc, host.ID, wheelTestAutomobile)
			otherHost := newGaragePartItem(t, f, sc, "Other synthetic host", 1)
			registerWheelVehicle(t, f, sc, otherHost.ID, wheelTestAutomobile)
			tire := wheelFixture(t, f, sc, "Synthetic tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
			otherTire := wheelFixture(t, f, sc, "Other synthetic tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
			g := f.svc.Garage
			createRole := func(hostID uuid.UUID, component, position, name string) repo.ServiceRole {
				role, err := g.SaveEquipmentRole(sc, hostID, uuid.Nil, repo.EquipmentRoleUpdate{
					ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()},
					Name:           name, Component: component, Position: position,
				}, usageTestNow)
				require.NoError(t, err)
				return role
			}
			roles := []repo.ServiceRole{
				createRole(host.ID, garage.TireKind, "front_left", "First slot alias"),
				createRole(host.ID, garage.TireKind, "front_left", "Second slot alias"),
				createRole(host.ID, garage.TireKind, "front_left", "Third slot alias"),
			}
			slices.SortFunc(roles, func(a, b repo.ServiceRole) int { return slices.Compare(a.ID[:], b.ID[:]) })
			saveEvidence := func(part, hostID uuid.UUID, role repo.ServiceRole, state garage.CompatibilityState) {
				_, err := g.SaveCompatibility(sc, part, uuid.Nil, repo.CompatibilityInput{
					ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, HostID: hostID,
					RoleID: role.ID, State: state, Source: "owner", Constraints: "Synthetic test evidence",
				}, usageTestNow)
				require.NoError(t, err)
			}
			saveEvidence(tire.ItemID, host.ID, roles[1], garage.FitIncompatible)
			saveEvidence(tire.ItemID, host.ID, roles[2], garage.FitConditional)
			input := repo.WheelFitmentInput{
				RequestKey: uuid.NewString(), Reason: "Synthetic fitment",
				Changes: []repo.WheelFitmentChange{wheelFit(tire.ItemID, host.ID, "front_left", "2025-10-01", 1)},
			}
			want := []string{"fitment_unverified", "recorded_fit_conditions", "recorded_incompatibility"}
			preview, err := g.ChangeWheelFitment(sc, input, true, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, want, preview.Warnings)
			require.Nil(t, preview.ID)
			require.Equal(t, &roles[0].ID, preview.Changes[0].RoleID)
			saveEvidence(tire.ItemID, host.ID, roles[0], garage.FitIncompatible)
			// Repeated evidence for the same outcome is still one warning code.
			preview, err = g.ChangeWheelFitment(sc, input, true, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, want, preview.Warnings)
			_, err = g.ChangeWheelFitment(sc, input, false, usageTestNow)
			require.ErrorIs(t, err, garage.ErrInstallationConflict)
			require.Zero(t, f.client.GarageInstallation.Query().CountX(sc))
			input.ConfirmWarnings = true
			saved, err := g.ChangeWheelFitment(sc, input, false, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, want, saved.Warnings)
			require.Equal(t, &roles[0].ID, saved.Changes[0].RoleID)
			replayed, err := g.ChangeWheelFitment(sc, input, false, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, saved.ID, replayed.ID)
			require.Equal(t, want, replayed.Warnings)

			// Evidence must remain scoped to the same part, host, component, position, and active role.
			right := createRole(host.ID, garage.TireKind, "front_right", "Right slot")
			retired := createRole(host.ID, garage.TireKind, "front_right", "Retired alias")
			// Retire the higher ID so the existing automatic selection remains unchanged.
			if slices.Compare(retired.ID[:], right.ID[:]) < 0 {
				right, retired = retired, right
			}
			saveEvidence(otherTire.ItemID, host.ID, retired, garage.FitIncompatible)
			_, err = g.SaveEquipmentRole(sc, host.ID, retired.ID, repo.EquipmentRoleUpdate{
				ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: retired.Revision},
				Name:           retired.Name, Component: retired.Component, Position: retired.Position, Retired: true,
			}, usageTestNow)
			require.NoError(t, err)
			saveEvidence(otherTire.ItemID, host.ID, roles[0], garage.FitIncompatible)
			saveEvidence(otherTire.ItemID, host.ID,
				createRole(host.ID, garage.WheelKind, "front_right", "Other component"), garage.FitConditional)
			saveEvidence(otherTire.ItemID, otherHost.ID,
				createRole(otherHost.ID, garage.TireKind, "front_right", "Other host"), garage.FitIncompatible)
			saveEvidence(tire.ItemID, host.ID, right, garage.FitConditional)
			input = repo.WheelFitmentInput{
				RequestKey: uuid.NewString(),
				Changes:    []repo.WheelFitmentChange{wheelFit(otherTire.ItemID, host.ID, "front_right", "2025-10-01", 1)},
			}
			preview, err = g.ChangeWheelFitment(sc, input, true, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, []string{"fitment_unverified"}, preview.Warnings)
			require.Equal(t, &right.ID, preview.Changes[0].RoleID)
			saveEvidence(otherTire.ItemID, host.ID, right, garage.FitConditional)
			preview, err = g.ChangeWheelFitment(sc, input, true, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, []string{"fitment_unverified", "recorded_fit_conditions"}, preview.Warnings)

			// A batched fit must not cross-match one part's evidence with another
			// part's selected physical slot.
			rearLeft := createRole(host.ID, garage.TireKind, "rear_left", "Rear left slot")
			rearRight := createRole(host.ID, garage.TireKind, "rear_right", "Rear right slot")
			leftTire := wheelFixture(t, f, sc, "Batch left tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
			rightTire := wheelFixture(t, f, sc, "Batch right tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
			saveEvidence(leftTire.ItemID, host.ID, rearRight, garage.FitIncompatible)
			saveEvidence(rightTire.ItemID, host.ID, rearLeft, garage.FitConditional)
			input = repo.WheelFitmentInput{
				RequestKey: uuid.NewString(),
				Changes: []repo.WheelFitmentChange{
					wheelFit(leftTire.ItemID, host.ID, "rear_left", "2025-10-01", 1),
					wheelFit(rightTire.ItemID, host.ID, "rear_right", "2025-10-01", 1),
				},
			}
			preview, err = g.ChangeWheelFitment(sc, input, true, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, []string{"fitment_unverified"}, preview.Warnings)
		})
	}
}
