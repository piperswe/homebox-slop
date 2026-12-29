package services

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const fixtureVIN = "1M8GDM9AXKP042788"

func TestVehicleLifecycleDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			checkVehicleLifecycle(t, f)
		})
	}
}

func checkVehicleLifecycle(t *testing.T, f garageFixture) { //nolint:gocyclo // lifecycle assertions follow one vehicle through every operation
	t.Helper()
	ctx := context.Background()
	g, err := f.repos.Groups.GroupCreate(ctx, "Vehicles", uuid.Nil)
	require.NoError(t, err)
	foreign, err := f.repos.Groups.GroupCreate(ctx, "Other inventory", uuid.Nil)
	require.NoError(t, err)
	owner := Context{Context: ctx, GID: g.ID, UID: uuid.New()}
	other := Context{Context: ctx, GID: foreign.ID, UID: owner.UID}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

	car, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Unvalued car", Quantity: 1})
	require.NoError(t, err)
	legacyPurchaseDate := time.Date(1, time.January, 1, 0, 0, 0, 0, time.FixedZone("legacy CST", -6*60*60))
	_, err = f.client.Entity.UpdateOneID(car.ID).SetSerialNumber("Original serial").SetPurchaseDate(legacyPurchaseDate).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	update := repo.VehicleUpdate{Kind: "automobile", RequestKey: "enable", VIN: fixtureVIN}
	_, err = f.svc.Garage.SaveVehicle(owner, car.ID, update, now)
	require.ErrorIs(t, err, repo.ErrGarageDisabled)

	_, err = f.repos.Groups.GroupUpdate(ctx, g.ID, repo.GroupUpdate{Name: g.Name, Currency: g.Currency,
		Garage: &repo.GarageSettingsUpdate{Enabled: new(true)}})
	require.NoError(t, err)
	stopped := New(f.repos, WithGarageConfig(config.GarageConf{EmergencyStop: true}))
	_, err = stopped.Garage.SaveVehicle(owner, car.ID, update, now)
	require.ErrorIs(t, err, repo.ErrGarageEmergencyStop)

	review, err := f.svc.Garage.PreviewVehicle(owner, car.ID, update)
	require.NoError(t, err)
	require.Equal(t, []string{"serial_conflict"}, review.Warnings)
	_, err = f.svc.Garage.SaveVehicle(owner, car.ID, update, now)
	require.ErrorIs(t, err, repo.ErrVehicleReview)
	update.ReviewIdentifiers = true
	before, err := f.repos.Value.Report(ctx, g.ID)
	require.NoError(t, err)
	saved, err := f.svc.Garage.SaveVehicle(owner, car.ID, update, now)
	require.NoError(t, err)
	require.Equal(t, car.ID, saved.EntityID)
	require.Equal(t, 1, saved.Profile.Revision)
	require.Nil(t, saved.Profile.Identifiers)
	require.Len(t, saved.Activity, 1)
	assert.Equal(t, "enabled", saved.Activity[0].Kind)
	assert.True(t, saved.Activity[0].At.Equal(now))
	replayed, err := f.svc.Garage.SaveVehicle(owner, car.ID, update, now.Add(time.Second))
	require.NoError(t, err)
	assert.Equal(t, saved, replayed)
	changed := update
	changed.Trim = "Sport"
	_, err = f.svc.Garage.SaveVehicle(owner, car.ID, changed, now)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)
	after, err := f.repos.Value.Report(ctx, g.ID)
	require.NoError(t, err)
	for i := range before.Items {
		if before.Items[i].ID == car.ID {
			assert.False(t, before.Items[i].IsVehicle)
			before.Items[i].IsVehicle = true
		}
	}
	assert.Equal(t, before, after, "a Garage profile makes the item a vehicle and changes nothing else in the report")

	_, err = f.svc.Garage.Vehicle(other, car.ID, true, true)
	require.True(t, ent.IsNotFound(err), "%v", err)
	detail, err := f.svc.Garage.Vehicle(owner, car.ID, true, true)
	require.NoError(t, err)
	require.Equal(t, fixtureVIN, detail.Profile.Identifiers.VIN)
	require.Equal(t, "Original serial", detail.Profile.Identifiers.ItemSerial)
	workload := owner
	workload.Context = SetWorkloadIdentityAuth(ctx, uuid.New())
	_, err = f.svc.Garage.Vehicle(workload, car.ID, true, true)
	require.ErrorIs(t, err, ErrVehicleIdentifiers)

	moto, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Chain motorcycle", Quantity: 1})
	require.NoError(t, err)
	motoData := repo.VehicleUpdate{Kind: "motorcycle", RequestKey: "moto", VIN: "1m8gdm9axkp042788"}
	review, err = f.svc.Garage.PreviewVehicle(owner, moto.ID, motoData)
	require.NoError(t, err)
	assert.Equal(t, []string{"duplicate_vin"}, review.Warnings)
	motoData.VIN = "pre-1981"
	review, err = f.svc.Garage.PreviewVehicle(owner, moto.ID, motoData)
	require.NoError(t, err)
	assert.Equal(t, []string{"nonstandard_vin"}, review.Warnings)
	motoData.ReviewIdentifiers = true
	motorcycle, err := f.svc.Garage.SaveVehicle(owner, moto.ID, motoData, now)
	require.NoError(t, err)
	assert.Equal(t, "chain", motorcycle.Profile.Capabilities.FinalDrive)
	assert.Nil(t, motorcycle.ModelYear)

	bike, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Electric bicycle", Quantity: 1})
	require.NoError(t, err)
	bikeKind, ok := f.svc.Garage.VehicleDefinitions().Kind("bicycle")
	require.True(t, ok)
	bikeKind.Defaults.Propulsion = "electric_assist"
	bikeKind.Defaults.Battery = "traction"
	bicycle, err := f.svc.Garage.SaveVehicle(owner, bike.ID, repo.VehicleUpdate{Kind: "bicycle", RequestKey: "bike",
		FrameNumber: "my-frame", Capabilities: &bikeKind.Defaults}, now)
	require.NoError(t, err)
	assert.True(t, bicycle.Profile.Capabilities.RidingHours)
	assert.False(t, bicycle.Profile.Capabilities.Registration)
	assert.Equal(t, "none", bicycle.Profile.Capabilities.DistanceUnit)
	assert.Equal(t, "frame", bicycle.Profile.Capabilities.IdentifierFormat)

	checkVehicleRevisionRace(t, f, owner, car, saved, now)
	checkVehicleInventoryGuards(t, f, owner, car, now)
	page, err := f.svc.Garage.Vehicles(owner, repo.VehicleQuery{Limit: 1}, false, false)
	require.NoError(t, err)
	assert.Equal(t, g.ID, page.GroupID)
	require.Len(t, page.Vehicles, 1)
	require.NotNil(t, page.NextCursor)
	second, err := f.svc.Garage.Vehicles(owner, repo.VehicleQuery{Cursor: *page.NextCursor}, false, false)
	require.NoError(t, err)
	require.Len(t, second.Vehicles, 2)
	encoded, err := json.Marshal([]repo.VehiclePage{page, second})
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), fixtureVIN)
	assert.NotContains(t, string(encoded), "Original serial")
	assert.NotContains(t, string(encoded), "my-frame")

	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(ctx, g.ID, moto.ID, true))
	_, err = f.svc.Garage.Vehicle(owner, moto.ID, false, true)
	require.True(t, ent.IsNotFound(err), "%v", err)
	_, err = f.repos.Groups.GroupUpdate(ctx, foreign.ID, repo.GroupUpdate{Name: foreign.Name, Currency: foreign.Currency,
		Garage: &repo.GarageSettingsUpdate{Enabled: new(true)}})
	require.NoError(t, err)
	foreignCar, err := f.repos.Entities.Create(ctx, foreign.ID, repo.EntityCreate{Name: "Another car", Quantity: 1})
	require.NoError(t, err)
	// The VIN warning is collection-local even when the same user receives both scopes.
	_, err = f.svc.Garage.SaveVehicle(other, foreignCar.ID, repo.VehicleUpdate{Kind: "automobile",
		RequestKey: "enable", VIN: fixtureVIN}, now)
	require.NoError(t, err)
	_, err = f.repos.Entities.WipeInventory(ctx, g.ID, false, false, false)
	require.NoError(t, err)
	count, err := f.client.VehicleProfile.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	_, err = f.repos.Groups.GroupDelete(ctx, foreign.ID)
	require.NoError(t, err)
	count, err = f.client.VehicleProfile.Query().Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestGarageListIncludesInventorySummaryOnRequest(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx := context.Background()
	group, err := f.repos.Groups.GroupCreate(ctx, "Garage inventory", uuid.Nil)
	require.NoError(t, err)
	owner := Context{Context: ctx, GID: group.ID, UID: uuid.New()}
	other, err := f.repos.Groups.GroupCreate(ctx, "Other collection", uuid.Nil)
	require.NoError(t, err)
	otherOwner := Context{Context: ctx, GID: other.ID, UID: owner.UID}
	enableGarage := func(g repo.Group) {
		t.Helper()
		_, err := f.repos.Groups.GroupUpdate(ctx, g.ID, repo.GroupUpdate{
			Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: new(true)},
		})
		require.NoError(t, err)
	}

	q := repo.VehicleQuery{Search: "Fixture coupe", IncludeItem: true}
	disabled, err := f.svc.Garage.Vehicles(owner, q, true, false)
	require.NoError(t, err)
	require.NotNil(t, disabled.Vehicles)
	require.Empty(t, disabled.Vehicles)
	enableGarage(group)
	enableGarage(other)

	locationType, err := f.repos.EntityTypes.GetDefault(ctx, group.ID, true)
	require.NoError(t, err)
	location, err := f.repos.Entities.Create(ctx, group.ID, repo.EntityCreate{Name: "Bay", EntityTypeID: locationType.ID})
	require.NoError(t, err)
	parent, err := f.repos.Entities.Create(ctx, group.ID, repo.EntityCreate{Name: "Fleet", Quantity: 1})
	require.NoError(t, err)
	tag, err := f.repos.Tags.Create(ctx, group.ID, repo.TagCreate{Name: "Classics"})
	require.NoError(t, err)
	car, err := f.repos.Entities.Create(ctx, group.ID, repo.EntityCreate{
		Name: q.Search, Description: "Weekend car", Manufacturer: "Example Motors", ModelNumber: "Coupe",
		Quantity: 1, ParentID: parent.ID, LocationID: location.ID, TagIDs: []uuid.UUID{tag.ID},
	})
	require.NoError(t, err)
	_, err = f.client.Entity.UpdateOneID(car.ID).SetAssetID(42).SetInsured(true).SetPurchasePrice(2500).
		SetSerialNumber("private-list-serial").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	thumbnail, err := f.client.Attachment.Create().SetType(attachment.TypeThumbnail).SetPath("fixture/thumbnail.webp").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	photo, err := f.client.Attachment.Create().SetType(attachment.TypePhoto).SetPath("fixture/photo.jpg").
		SetPrimary(true).SetEntityID(car.ID).SetThumbnailID(thumbnail.ID).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	inventory, err := f.repos.Entities.QueryByGroup(ctx, group.ID, repo.EntityQuery{Search: q.Search, Page: -1, PageSize: -1})
	require.NoError(t, err)
	require.Len(t, inventory.Items, 1)
	inventoryItem := inventory.Items[0]
	assert.Equal(t, "Weekend car", inventoryItem.Description)
	assert.InDelta(t, 1, inventoryItem.Quantity, 0)
	assert.InDelta(t, 2500, inventoryItem.PurchasePrice, 0)
	assert.True(t, inventoryItem.Insured)
	assert.Equal(t, repo.AssetID(42), inventoryItem.AssetID)
	assert.False(t, inventoryItem.CreatedAt.IsZero())
	assert.False(t, inventoryItem.UpdatedAt.IsZero())
	require.NotNil(t, inventoryItem.Parent)
	assert.Equal(t, parent.ID, inventoryItem.Parent.ID)
	require.NotNil(t, inventoryItem.Location)
	assert.Equal(t, location.ID, inventoryItem.Location.ID)
	require.Len(t, inventoryItem.Tags, 1)
	assert.Equal(t, tag.ID, inventoryItem.Tags[0].ID)
	assert.Equal(t, &photo.ID, inventoryItem.ImageID)
	assert.Equal(t, &thumbnail.ID, inventoryItem.ThumbnailId)

	candidates, err := f.svc.Garage.Vehicles(owner, q, true, false)
	require.NoError(t, err)
	require.Len(t, candidates.Vehicles, 1)
	require.Equal(t, &inventoryItem, candidates.Vehicles[0].Item)
	foreign, err := f.svc.Garage.Vehicles(otherOwner, q, true, false)
	require.NoError(t, err)
	require.Empty(t, foreign.Vehicles)

	_, err = f.svc.Garage.SaveVehicle(owner, car.ID, repo.VehicleUpdate{
		Kind: catalogAutomobile, VIN: fixtureVIN, RequestKey: "browse-fixture", ReviewIdentifiers: true,
	}, time.Now())
	require.NoError(t, err)
	current, err := f.repos.Entities.QueryByGroup(ctx, group.ID, repo.EntityQuery{Search: q.Search, Page: -1, PageSize: -1})
	require.NoError(t, err)
	require.Len(t, current.Items, 1)
	vehicles, err := f.svc.Garage.Vehicles(owner, q, false, false)
	require.NoError(t, err)
	require.Len(t, vehicles.Vehicles, 1)
	require.Equal(t, &current.Items[0], vehicles.Vehicles[0].Item)
	body, err := json.Marshal(vehicles)
	require.NoError(t, err)
	require.NotContains(t, string(body), fixtureVIN)
	require.NotContains(t, string(body), "private-list-serial")
}

func checkVehicleRevisionRace(t *testing.T, f garageFixture, owner Context, car repo.EntityOut, saved repo.VehicleDetail, now time.Time) {
	t.Helper()
	errs := make(chan error, 2)
	for _, trim := range []string{"Standard", "Touring"} {
		go func() {
			_, err := f.svc.Garage.SaveVehicle(owner, car.ID, repo.VehicleUpdate{Kind: "automobile",
				RequestKey: trim, VIN: fixtureVIN, ExpectedRevision: 1, Capabilities: &saved.Profile.Capabilities,
				VehicleDescription: repo.VehicleDescription{ModelYear: new(1965), Trim: trim}}, now.Add(time.Second))
			errs <- err
		}()
	}
	a, b := <-errs, <-errs
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, repo.ErrVehicleRevision)
	profile, err := f.svc.Garage.Vehicle(owner, car.ID, false, true)
	require.NoError(t, err)
	require.Equal(t, 2, profile.Profile.Revision)
	require.NotNil(t, profile.ModelYear)
	assert.Equal(t, 1965, *profile.ModelYear)
}

func checkVehicleInventoryGuards(t *testing.T, f garageFixture, owner Context, car repo.EntityOut, now time.Time) {
	t.Helper()
	gid := owner.GID
	ctx := owner.Context
	require.ErrorIs(t, f.repos.Entities.Patch(ctx, gid, car.ID, repo.EntityPatch{Quantity: new(2.0)}), repo.ErrGarageIdentity)
	locType, err := f.repos.EntityTypes.GetDefault(ctx, gid, true)
	require.NoError(t, err)
	require.ErrorIs(t, f.repos.Entities.Patch(ctx, gid, car.ID, repo.EntityPatch{EntityTypeID: locType.ID}), repo.ErrGarageIdentity)
	require.ErrorIs(t, f.repos.Entities.DeleteByGroup(ctx, gid, car.ID), repo.ErrGarageDelete)
	preview, err := f.repos.Entities.DeletionPreview(ctx, gid, car.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, preview.VehicleProfiles)
	assert.Zero(t, preview.GarageCorrections)
	copyItem, err := f.repos.Entities.Duplicate(ctx, gid, car.ID, repo.DuplicateOptions{CopyMaintenance: true, CopyAttachments: true})
	require.NoError(t, err)
	assert.Empty(t, copyItem.SerialNumber)
	_, err = f.svc.Garage.Vehicle(owner, copyItem.ID, false, true)
	require.True(t, ent.IsNotFound(err), "%v", err)

	date := types.DateFromTime(now)
	_, err = f.repos.MaintEntry.Create(ctx, gid, car.ID, repo.MaintenanceEntryCreate{Name: "Pending", ScheduledDate: date})
	require.NoError(t, err)
	active, err := f.repos.MaintEntry.GetScheduled(ctx, gid, date)
	require.NoError(t, err)
	require.Len(t, active, 1)

	update := repo.EntityUpdate{ID: car.ID, Name: "Renamed car", Quantity: 1, EntityTypeID: car.EntityType.ID,
		SerialNumber: "Original serial", SoldDate: date}
	_, err = f.repos.Entities.UpdateByGroup(ctx, gid, update)
	require.NoError(t, err)
	former, err := f.svc.Garage.Vehicles(owner, repo.VehicleQuery{Lifecycle: garage.Former}, false, false)
	require.NoError(t, err)
	require.Len(t, former.Vehicles, 1)
	assert.Equal(t, car.ID, former.Vehicles[0].EntityID)
	assert.Equal(t, "Renamed car", former.Vehicles[0].Name)
	pending, err := f.repos.MaintEntry.GetScheduled(ctx, gid, date)
	require.NoError(t, err)
	assert.Empty(t, pending)
	detail, err := f.svc.Garage.Vehicle(owner, car.ID, true, true)
	require.NoError(t, err)
	assert.Equal(t, 1, detail.PendingMaintenance)
	assert.Equal(t, fixtureVIN, detail.Profile.Identifiers.VIN)

	update.SoldDate = types.Date{}
	_, err = f.repos.Entities.UpdateByGroup(ctx, gid, update)
	require.ErrorIs(t, err, repo.ErrGarageResume)
	update.ConfirmGarageResume = true
	_, err = f.repos.Entities.UpdateByGroup(ctx, gid, update)
	require.NoError(t, err)
	require.NoError(t, f.repos.Entities.Patch(ctx, gid, car.ID, repo.EntityPatch{Archived: new(true)}))
	archived, err := f.svc.Garage.Vehicles(owner, repo.VehicleQuery{Lifecycle: garage.Archived}, false, false)
	require.NoError(t, err)
	require.Len(t, archived.Vehicles, 1)
	assert.Equal(t, car.ID, archived.Vehicles[0].EntityID)
	require.ErrorIs(t, f.repos.Entities.Patch(ctx, gid, car.ID, repo.EntityPatch{Archived: new(false)}), repo.ErrGarageResume)
	require.NoError(t, f.repos.Entities.Patch(ctx, gid, car.ID, repo.EntityPatch{Archived: new(false), ConfirmGarageResume: true}))
}

func TestVehicleCandidateEligibilityDatabaseParity(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			checkVehicleCandidateEligibility(t, f)
		})
	}
}

func checkVehicleCandidateEligibility(t *testing.T, f garageFixture) {
	t.Helper()
	sc, _ := usageFixture(t, f)
	g := f.svc.Garage
	const prefix = "Vehicle eligibility fixture"
	items := make([]uuid.UUID, 0, 5)
	for range 5 {
		items = append(items, newGaragePartItem(t, f, sc, prefix, 1).ID)
	}
	slices.SortFunc(items, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	wheel, supply, purchase := items[0], items[1], items[2]
	_, err := g.SaveWheelItem(sc, wheel, repo.WheelItemInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "wheel-eligibility"}, WheelSpec: garage.WheelSpec{Kind: garage.TireKind},
	}, usageTestNow)
	require.NoError(t, err)
	require.NoError(t, f.client.GarageStockMovement.Create().SetGroupID(sc.GID).SetItemID(supply).
		SetPurchaseItemID(purchase).SetSourceLineID(uuid.New()).SetDelta(-1).Exec(sc))

	query := repo.VehicleQuery{Search: prefix, Limit: 1}
	page, err := g.Vehicles(sc, query, true, false)
	require.NoError(t, err)
	require.Len(t, page.Vehicles, 1)
	require.Equal(t, items[3], page.Vehicles[0].EntityID)
	require.NotNil(t, page.NextCursor)
	require.Equal(t, items[3], *page.NextCursor)
	query.Cursor = *page.NextCursor
	page, err = g.Vehicles(sc, query, true, false)
	require.NoError(t, err)
	require.Len(t, page.Vehicles, 1)
	require.Equal(t, items[4], page.Vehicles[0].EntityID)
	require.Nil(t, page.NextCursor)
	for index, id := range items {
		detail, err := g.Vehicle(sc, id, false, false)
		require.NoError(t, err)
		require.Equal(t, index >= 3, detail.CanEnable)
		update := repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: "vehicle-candidate-" + id.String()}
		_, previewErr := g.PreviewVehicle(sc, id, update)
		_, saveErr := g.SaveVehicle(sc, id, update, usageTestNow)
		switch id {
		case wheel:
			require.ErrorIs(t, previewErr, repo.ErrVehicleIneligible)
			require.ErrorIs(t, saveErr, repo.ErrVehicleIneligible)
		case supply, purchase:
			require.ErrorIs(t, previewErr, garage.ErrStockConflict)
			require.ErrorIs(t, saveErr, garage.ErrStockConflict)
		default:
			require.NoError(t, previewErr)
			require.NoError(t, saveErr)
		}
	}
}
