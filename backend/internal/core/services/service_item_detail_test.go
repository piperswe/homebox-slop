package services

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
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
			require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetSerialNumber("private-serial").Exec(repo.FixtureCtx(ctx)))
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
			require.False(t, eligible.SuppliedParts)
			supply, err := f.repos.Entities.Create(auth, g.ID, repo.EntityCreate{Name: "Oil", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.GarageStockMovement.Create().SetGroupID(g.ID).SetItemID(supply.ID).
				SetPurchaseItemID(supply.ID).SetSourceLineID(uuid.New()).SetDelta(-1).Exec(ctx))
			used, err := f.svc.Garage.ItemDetail(auth, supply.ID)
			require.NoError(t, err)
			require.True(t, used.SuppliedParts)
			require.False(t, used.CanSetupCable || used.CanCreateIssue || used.Garage.CanEnable)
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
			// US25: ties must survive a page boundary without skipping records.
			for i := 0; i < 37; i++ {
				require.NoError(t, f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Inspect").SetDate(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)).SetCost(0).Exec(ctx))
			}
			// Mixed offsets, including fractions shorter than nine digits, used to
			// skip rows when a local timestamp followed a UTC cursor on SQLite.
			for i := range 8 {
				at := time.Date(2025, 1, 1, 0, 0, i, i*1000000, time.UTC).In(time.FixedZone("local", (i%3-1)*6*3600))
				require.NoError(t, f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Local").SetDate(at).SetCost(0).Exec(ctx))
			}
			all, err := f.repos.Garage.DetailActivity(auth, g.ID, item.ID, "", 50)
			require.NoError(t, err)
			var paged []repo.DetailEvent
			seen := map[uuid.UUID]bool{}
			cursor := ""
			for n := 0; n < 15; n++ {
				page, err := f.repos.Garage.DetailActivity(auth, g.ID, item.ID, cursor, 5)
				require.NoError(t, err)
				require.LessOrEqual(t, len(page.Events), 5)
				paged = append(paged, page.Events...)
				for _, event := range page.Events {
					if event.Kind == "maintenance" {
						require.False(t, seen[event.RecordID])
						seen[event.RecordID] = true
					}
				}
				cursor = page.NextCursor
				if cursor == "" {
					break
				}
				_, err = f.repos.Garage.DetailActivity(auth, other.ID, item.ID, cursor, 5)
				require.ErrorIs(t, err, repo.ErrActivityCursor)
			}
			require.Empty(t, cursor)
			require.Len(t, seen, 45)
			require.Equal(t, all.Events, paged)
			readings := 0
			for _, event := range all.Events {
				if event.Kind == "reading" {
					readings++
					require.Equal(t, "41820", event.Quantity)
					require.Equal(t, "mi", event.Unit)
				}
			}
			require.Equal(t, 1, readings)
			_, err = f.repos.Garage.DetailActivity(auth, other.ID, item.ID, "", 5)
			require.True(t, ent.IsNotFound(err))
			// Overview says how exact a sale's date is, as the list under More does.
			for precision, date := range map[garage.DispositionPrecision]string{garage.DispositionMonth: "2026-01", garage.DispositionUndated: ""} {
				require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetGarageDispositionKind("sale").
					SetGarageDispositionPrecision(string(precision)).SetGarageDispositionDate(date).Exec(repo.FixtureCtx(ctx)))
				latest := get().Garage.Activity
				require.Len(t, latest, 1)
				require.Equal(t, []string{"sold", string(precision), date}, []string{latest[0].Kind, latest[0].Precision, latest[0].DateFrom})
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
			require.NoError(t, f.client.CableProfile.Create().SetGroupID(g.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(3).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Exec(repo.FixtureCtx(ctx)))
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
			require.Empty(t, disabled.CableKind)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			denied := get(repo.CableNone)
			require.Equal(t, "ordinary", denied.Profile)
			require.Equal(t, "denied", denied.CableAccess)
			require.Zero(t, denied.CableRevision)
			require.Empty(t, denied.CableKind)
			for _, scope := range []string{repo.CableRead, repo.CableWrite} {
				d := get(scope)
				require.Equal(t, scope, d.CableAccess)
				require.Equal(t, "cable", d.Profile)
				require.Equal(t, int64(3), d.CableRevision)
				require.Equal(t, "cable", d.CableKind)
			}
			// US24: uses are scoped to the original and authorized again on every page.
			file, err := f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{Title: "Scope", Content: strings.NewReader("measurement")}, attachment.TypeManual, false)
			require.NoError(t, err)
			profile, err := f.client.CableProfile.Query().Only(ctx)
			require.NoError(t, err)
			for range 3 {
				require.NoError(t, f.client.CableEvidence.Create().SetProfileID(profile.ID).SetGroupID(g.ID).SetAttachmentID(file.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetNotes("").SetCitation("").Exec(ctx))
			}
			access := repo.WithCableActor(ctx, owner.ID, repo.CableRead)
			enabled, err := f.repos.Groups.GroupByID(ctx, g.ID)
			require.NoError(t, err)
			first, err := f.repos.Entities.DetailReferences(access, enabled, item.ID, file.ID, "", 2)
			require.NoError(t, err)
			require.Len(t, first.Uses, 2)
			require.NotEmpty(t, first.NextCursor)
			second, err := f.repos.Entities.DetailReferences(access, enabled, item.ID, file.ID, first.NextCursor, 2)
			require.NoError(t, err)
			require.Len(t, second.Uses, 1)
			require.Empty(t, second.NextCursor)
			require.NotEqual(t, first.Uses[1].ID, second.Uses[0].ID)
			hidden, err := f.repos.Entities.DetailReferences(repo.WithCableActor(ctx, owner.ID, repo.CableNone), enabled, item.ID, file.ID, first.NextCursor, 2)
			require.NoError(t, err)
			require.Empty(t, hidden.Uses)
			_, err = f.repos.Entities.DetailReferences(access, enabled, uuid.New(), file.ID, "", 2)
			require.True(t, ent.IsNotFound(err))
			candidates, err := f.repos.Garage.ListVehicleCandidates(ctx, g.ID, repo.VehicleQuery{}, false)
			require.NoError(t, err)
			require.Empty(t, candidates.Vehicles)
		})
	}
}
