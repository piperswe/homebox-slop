package services

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestItemDetailContext(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Garage", uuid.Nil)
			require.NoError(t, err)
			other, err := f.repos.Groups.GroupCreate(ctx, "Foreign", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			auth := Context{Context: repo.WithCableActor(ctx, owner.ID, repo.CableWrite), GID: g.ID, UID: owner.ID}
			item, err := f.repos.Entities.Create(auth, g.ID, repo.EntityCreate{Name: "Car", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetSerialNumber("private-serial").Exec(ctx))
			get := func() repo.ItemDetailContext {
				d, err := f.svc.Garage.ItemDetail(auth, item.ID)
				require.NoError(t, err)
				return d
			}
			ordinary := get()
			require.Equal(t, "ordinary", ordinary.Profile)
			require.Equal(t, "disabled", ordinary.CableAccess)
			require.False(t, ordinary.CanCreateIssue)
			require.Equal(t, "private-serial", *ordinary.Item.SerialNumber)
			_, err = f.svc.Garage.ItemDetail(Context{Context: ctx, GID: other.ID, UID: owner.ID}, item.ID)
			require.True(t, ent.IsNotFound(err), "%v", err)
			enable := func(enabled bool) {
				_, err = f.repos.Groups.GroupUpdate(auth, g.ID, repo.GroupUpdate{Name: g.Name, Currency: g.Currency, CablesEnabled: &enabled, Garage: &repo.GarageSettingsUpdate{Enabled: &enabled}})
				require.NoError(t, err)
			}
			enable(true)
			eligible := get()
			require.True(t, eligible.CanSetupCable)
			require.True(t, eligible.CanCreateIssue)
			require.True(t, eligible.Garage.CanEnable)
			_, err = f.svc.Garage.SaveVehicle(auth, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, VIN: fixtureVIN, RequestKey: "car", ReviewIdentifiers: true}, time.Now())
			require.NoError(t, err)
			meter, err := f.svc.Garage.SaveMeter(auth, item.ID, uuid.Nil, repo.MeterUpdate{
				MeterSettings: repo.MeterSettings{Name: "Distance", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true, PriorKnown: true}, RequestKey: "meter"}, usageTestNow)
			require.NoError(t, err)
			_, err = f.svc.Garage.RecordReading(auth, testCounterReading(item.ID, meter.ID, "2026-09-01", "41820", "mi", "initial"), usageTestNow)
			require.NoError(t, err)
			car := get()
			require.False(t, car.ReadingUnavailable)
			require.False(t, car.WorkUnavailable)
			require.NotNil(t, car.Latest)
			require.Equal(t, "41820", car.Latest.RawValue)
			require.Equal(t, "2026-09-01", car.Latest.At.Date)
			require.Equal(t, "vehicle", car.Profile)
			require.Equal(t, 1, car.Garage.Profile.Revision)
			require.True(t, car.IdentityLocked)
			require.False(t, car.CanSetupCable)
			encoded, err := json.Marshal(car)
			require.NoError(t, err)
			for _, secret := range []string{"serialNumber", "private-serial", fixtureVIN, "frameNumber", "itemSerial"} {
				require.NotContains(t, string(encoded), secret)
			}
			enable(false)
			historical := get()
			require.Equal(t, "vehicle", historical.Profile)
			require.False(t, historical.Garage.CanWrite)
			require.False(t, historical.CanCreateIssue)
		})
	}
}

func TestCableDetailAccess(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Library", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Cable", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.CableProfile.Create().SetGroupID(g.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(3).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Exec(ctx))
			get := func(scope string) repo.ItemDetailContext {
				auth := Context{Context: repo.WithCableActor(ctx, owner.ID, scope), GID: g.ID, UID: owner.ID}
				d, err := f.svc.Garage.ItemDetail(auth, item.ID)
				require.NoError(t, err)
				require.False(t, d.Garage.CanEnable)
				require.False(t, d.CanSetupCable)
				require.True(t, d.IdentityLocked)
				return d
			}
			disabled := get(repo.CableWrite)
			require.Equal(t, "ordinary", disabled.Profile)
			require.Zero(t, disabled.CableRevision)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			denied := get(repo.CableNone)
			require.Equal(t, "ordinary", denied.Profile)
			require.Equal(t, "denied", denied.CableAccess)
			require.Zero(t, denied.CableRevision)
			for _, scope := range []string{repo.CableRead, repo.CableWrite} {
				d := get(scope)
				require.Equal(t, scope, d.CableAccess)
				require.Equal(t, "cable", d.Profile)
				require.Equal(t, int64(3), d.CableRevision)
			}
			candidates, err := f.repos.Garage.ListVehicleCandidates(ctx, g.ID, repo.VehicleQuery{}, false)
			require.NoError(t, err)
			require.Empty(t, candidates.Vehicles)
		})
	}
}
