package services

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	garageM6MigrationID = 20261231000011
	wheelTestAutomobile = "automobile"
)

func TestGarageWheelsDatabaseParity(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			checkWheelUpgradeClaims(t, driver)
			f := wheelUpgradeFixture(t, driver)
			sc, car := usageFixture(t, f)
			registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
			set, tire := seasonalWheelUsage(t, f, sc, car)
			checkWheelVisitMeasurement(t, f, sc, car.ID, tire.ItemID)
			checkNestedWheelWork(t, f, sc, car.ID, tire.ItemID)
			checkPartialSetConcurrency(t, f, sc)
			checkStaggeredRotationWarning(t, f, sc)
			checkBikeWheelsetChanges(t, f, sc)
			checkWheelWarningMetadata(t, f, sc)
			checkChangeoverPhysicalCoverage(t, f, sc)
			checkWheelArchiveAndWipe(t, f, sc, set)
		})
	}
}

func TestWheelPositionsAtInstallationBoundary(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, vehicle := usageFixture(t, f)
			registerWheelVehicle(t, f, sc, vehicle.ID, wheelTestAutomobile)
			older := wheelFixture(t, f, sc, "Original wheel", garage.WheelSpec{Kind: garage.WheelKind}, nil)
			newer := wheelFixture(t, f, sc, "Replacement wheel", garage.WheelSpec{Kind: garage.WheelKind}, nil)
			const corner = "front_left"
			const day = "2026-05-03"
			original := saveWheelFit(t, f, sc, wheelFit(older.ItemID, vehicle.ID, corner, day, 1))
			saveWheelFit(t, f, sc, wheelRemove(wheelActionPart(t, original, older.ItemID), day, 3),
				wheelFit(newer.ItemID, vehicle.ID, corner, day, 3))

			check := func(order int, expected uuid.UUID) {
				t.Helper()
				point := &garage.UsagePoint{Date: day, Order: order}
				page, err := f.svc.Garage.TireSetsAt(sc, vehicle.ID, uuid.Nil, 20, usageTestNow, point)
				require.NoError(t, err)
				for _, position := range page.Positions {
					if position.Position == corner {
						require.Len(t, position.Mounted, 1)
						require.Equal(t, expected, position.Mounted[0].PartID)
						return
					}
				}
				t.Fatal("front-left corner is missing")
			}
			check(2, older.ItemID)
			check(4, newer.ItemID)
			_, err := f.svc.Garage.TireSetsAt(sc, vehicle.ID, uuid.Nil, 20, usageTestNow, &garage.UsagePoint{Date: day, Order: 0})
			require.ErrorIs(t, err, garage.ErrUsageInput)
		})
	}
}

func TestNestedWheelServiceOnRemovalDay(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("service before ancestor dismount", func(t *testing.T) { checkNestedWheelServiceOnRemovalDay(t, f, true) })
			t.Run("tire dismount before service", func(t *testing.T) { checkNestedWheelServiceOnRemovalDay(t, f, false) })
		})
	}
}

func checkNestedWheelServiceOnRemovalDay(t *testing.T, f garageFixture, serviceFirst bool) {
	t.Helper()
	sc, car := usageFixture(t, f)
	const position, fitDay, removalDay = "front_left", "2025-10-01", "2025-10-03"
	registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
	set := wheelFixture(t, f, sc, "Nested service set", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four"}, nil)
	wheel := wheelFixture(t, f, sc, "Nested service wheel", garage.WheelSpec{Kind: garage.WheelKind}, nil)
	tire := wheelFixture(t, f, sc, "Outgoing service tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	fitted := saveWheelFit(t, f, sc, wheelFit(set.ItemID, car.ID, "", fitDay, 1),
		wheelFit(wheel.ItemID, set.ItemID, position, fitDay, 1), wheelFit(tire.ItemID, wheel.ItemID, garage.WheelNestedSlot, fitDay, 1))
	tireMount := wheelActionPart(t, fitted, tire.ItemID)
	role, err := f.svc.Garage.SaveEquipmentRole(sc, car.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()},
		Name: "Tire replacement corner", Component: garage.TireKind, Position: position}, usageTestNow)
	require.NoError(t, err)
	line := serviceLine("tire.replace", nil)
	line.RoleID = &role.ID
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: tire.ItemID, InstallationID: &tireMount.ID}
	log := func(day string) (repo.ServiceVisit, error) {
		return f.svc.Garage.SaveServiceVisit(sc, car.ID, uuid.Nil, repo.ServiceVisitInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: "Replace outgoing tire", Date: day,
			ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
		}, false, usageTestNow)
	}
	var visit repo.ServiceVisit
	if serviceFirst {
		visit, err = log(removalDay)
		require.NoError(t, err)
		saveWheelFit(t, f, sc, wheelRemove(wheelActionPart(t, fitted, set.ItemID), removalDay, 1))
	} else {
		saveWheelFit(t, f, sc, wheelRemove(tireMount, removalDay, 1))
		visit, err = log(removalDay)
		require.NoError(t, err)
	}
	work, err := f.svc.Garage.ComponentWork(sc, tire.ItemID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, work.Work, 1)
	require.Equal(t, &visit.ID, work.Work[0].VisitID)
	require.Equal(t, &tireMount.ID, work.Work[0].InstallationID)
	for _, day := range []string{"2025-09-30", "2025-10-04"} {
		_, err := log(day)
		require.ErrorIs(t, err, garage.ErrInstallationConflict)
	}
}

func wheelUpgradeFixture(t *testing.T, driver string) garageFixture {
	t.Helper()
	var scope Context
	var originalHost, originalInstall uuid.UUID
	f := newGarageFixtureFrom(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), garageM6MigrationID, func(before garageFixture) {
		var host repo.EntityOut
		scope, host = usageFixture(t, before)
		originalHost = host.ID
		part := newGaragePartItem(t, before, scope, "Component fitted before M7", 1)
		installed, err := before.client.GarageInstallation.Create().SetGroupID(scope.GID).SetPartID(part.ID).SetHostID(host.ID).Save(scope)
		require.NoError(t, err)
		originalInstall = installed.ID
		action, err := before.client.GarageInstallationAction.Create().SetGroupID(scope.GID).SetKind("change").SetActorLabel("Fixture owner").Save(scope)
		require.NoError(t, err)
		require.NoError(t, before.client.GarageInstallationRevision.Create().SetInstallationID(installed.ID).SetActionID(action.ID).
			SetRevision(1).SetStartDate("2025-01-01").SetStartOrder(1).Exec(scope))
	})
	page, err := f.svc.Garage.Installations(scope, originalHost, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 1)
	require.Equal(t, originalInstall, page.Installations[0].ID)
	return f
}

func registerWheelVehicle(t *testing.T, f garageFixture, ctx Context, id uuid.UUID, kind string) {
	t.Helper()
	definition, ok := garage.Definitions().Kind(kind)
	require.True(t, ok)
	_, err := f.svc.Garage.SaveVehicle(ctx, id, repo.VehicleUpdate{Kind: kind, RequestKey: uuid.NewString(), Capabilities: &definition.Defaults}, usageTestNow)
	require.NoError(t, err)
}

func wheelFixture(t *testing.T, f garageFixture, ctx Context, name string, spec garage.WheelSpec, prior *repo.WheelStartingDistance) *repo.WheelItemView {
	t.Helper()
	item := newGaragePartItem(t, f, ctx, name, 1)
	view, err := f.svc.Garage.SaveWheelItem(ctx, item.ID, repo.WheelItemInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, WheelSpec: spec, StartingDistance: prior,
	}, usageTestNow)
	require.NoError(t, err)
	return view
}

func wheelFit(part, host uuid.UUID, position, date string, order int) repo.WheelFitmentChange {
	return repo.WheelFitmentChange{Position: position, InstallationChangeInput: repo.InstallationChangeInput{
		Kind: garage.FitPart, PartID: part, HostID: &host, At: garage.UsagePoint{Date: date, Order: order},
	}}
}

func wheelRemove(row repo.InstallationView, date string, order int) repo.WheelFitmentChange {
	return repo.WheelFitmentChange{InstallationChangeInput: repo.InstallationChangeInput{
		Kind: garage.RemovePart, PartID: row.PartID, InstallationID: &row.ID, ExpectedRevision: row.Revision,
		At: garage.UsagePoint{Date: date, Order: order},
	}}
}

func wheelTransfer(row repo.InstallationView, host uuid.UUID, position, date string, order int) repo.WheelFitmentChange {
	change := wheelRemove(row, date, order)
	change.Kind, change.HostID, change.Position = garage.TransferPart, &host, position
	return change
}

func saveWheelFit(t *testing.T, f garageFixture, ctx Context, changes ...repo.WheelFitmentChange) repo.WheelFitmentView {
	t.Helper()
	result, err := f.svc.Garage.ChangeWheelFitment(ctx, repo.WheelFitmentInput{RequestKey: uuid.NewString(), Changes: changes, ConfirmWarnings: true}, false, usageTestNow)
	require.NoError(t, err)
	return result
}

func wheelCounter(t *testing.T, f garageFixture, ctx Context, host uuid.UUID, unit string) repo.MeterSummary {
	t.Helper()
	meter, err := f.svc.Garage.SaveMeter(ctx, host, uuid.Nil, repo.MeterUpdate{RequestKey: uuid.NewString(),
		MeterSettings: repo.MeterSettings{Name: testOdometerLabel, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: unit, Primary: true}}, usageTestNow)
	require.NoError(t, err)
	return meter
}

func wheelOdometer(t *testing.T, f garageFixture, ctx Context, host uuid.UUID, meter repo.MeterSummary, date, value string) repo.InstallationReadingInput {
	t.Helper()
	reading, err := f.svc.Garage.RecordReading(ctx, testCounterReading(host, meter.ID, date, value, meter.DisplayUnit, uuid.NewString()), usageTestNow)
	require.NoError(t, err)
	return repo.InstallationReadingInput{MeterID: meter.ID, ReadingID: reading.ID}
}

func seasonalWheelUsage(t *testing.T, f garageFixture, ctx Context, car repo.EntityOut) (*repo.WheelItemView, *repo.WheelItemView) {
	t.Helper()
	const start, off, refit, reading = "2025-01-01", "2025-01-03", "2025-01-20", "2025-01-21"
	const position, otherPosition = "front_left", "rear_left"
	set := wheelFixture(t, f, ctx, "Winter tire set", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four"}, nil)
	set.WarrantyNotes = "Reported receipt terms"
	require.NoError(t, f.client.GarageWheelItem.Update().Where(garagewheelitem.ItemID(set.ItemID)).SetWarrantyNotes(set.WarrantyNotes).Exec(ctx))
	tire := wheelFixture(t, f, ctx, "Winter tire A", garage.WheelSpec{Kind: garage.TireKind, Size: "Recorded size"},
		&repo.WheelStartingDistance{Value: "500", Unit: "mi", Complete: false})
	second := wheelFixture(t, f, ctx, "Winter tire B", garage.WheelSpec{Kind: garage.TireKind, Size: "Recorded size"}, nil)
	meter := wheelCounter(t, f, ctx, car.ID, "mi")
	fit := wheelFit(set.ItemID, car.ID, "", start, 1)
	fit.FitOdometerHost = &car.ID
	input := repo.WheelFitmentInput{RequestKey: uuid.NewString(), Changes: []repo.WheelFitmentChange{
		fit, wheelFit(tire.ItemID, set.ItemID, position, start, 1), wheelFit(second.ItemID, set.ItemID, otherPosition, start, 1),
	}, Odometers: []repo.WheelOdometer{{HostID: car.ID, VisitReading: repo.VisitReading{MeterID: &meter.ID,
		Observation: &garage.UsageObservation{At: fit.At, RawValue: "10000", Unit: "mi"}}}}}
	preview, err := f.svc.Garage.ChangeWheelFitment(ctx, input, true, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, preview.ID)
	require.Len(t, preview.Changes, 3)
	_, err = f.svc.Garage.ChangeWheelFitment(ctx, input, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	input.ConfirmWarnings = true
	mounted, err := f.svc.Garage.ChangeWheelFitment(ctx, input, false, usageTestNow)
	require.NoError(t, err)
	replayed, err := f.svc.Garage.ChangeWheelFitment(ctx, input, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, mounted.ID, replayed.ID)
	removed := wheelRemove(wheelActionPart(t, mounted, set.ItemID), off, 1)
	removed.RemovalReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, ctx, car.ID, meter, off, "13000")}
	saveWheelFit(t, f, ctx, removed)
	fit = wheelFit(set.ItemID, car.ID, "", refit, 1)
	fit.FitReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, ctx, car.ID, meter, refit, "20000")}
	refitted := saveWheelFit(t, f, ctx, fit)
	wheelOdometer(t, f, ctx, car.ID, meter, reading, "21000")
	for _, date := range []string{reading, "2025-01-22"} {
		now, err := time.Parse(time.DateOnly, date)
		require.NoError(t, err)
		for _, id := range []uuid.UUID{set.ItemID, tire.ItemID} {
			usage, err := f.svc.Garage.ComponentUsage(ctx, id, garage.Distance, "", "mi", now.Add(18*time.Hour))
			require.NoError(t, err)
			require.Equal(t, "4000", usage.Known)
			require.Equal(t, reading, usage.MeasuredThrough)
			require.NotContains(t, usage.Gaps, "meter_missing_or_ambiguous")
			if id == tire.ItemID {
				require.NotNil(t, usage.Prior)
				require.Equal(t, "500", usage.Prior.Value)
				require.Len(t, usage.StoredPeriods, 1)
			}
		}
	}
	rotation := repo.WheelFitmentInput{RequestKey: uuid.NewString(), Rotate: true, ConfirmWarnings: true, Changes: []repo.WheelFitmentChange{
		wheelTransfer(wheelActionPart(t, mounted, tire.ItemID), set.ItemID, otherPosition, reading, 5),
		wheelTransfer(wheelActionPart(t, mounted, second.ItemID), set.ItemID, position, reading, 5),
	}}
	rotated, err := f.svc.Garage.ChangeWheelFitment(ctx, rotation, false, usageTestNow)
	require.NoError(t, err)
	checkWheelReplacementAndTransfer(t, f, ctx, car.ID, meter, set, tire, wheelActionPart(t, refitted, set.ItemID), wheelActionPart(t, rotated, tire.ItemID))
	return set, second
}

func wheelActionPart(t *testing.T, action repo.WheelFitmentView, part uuid.UUID) repo.InstallationView {
	t.Helper()
	for _, row := range action.Changes {
		if row.PartID == part && row.End == nil {
			return row
		}
	}
	t.Fatalf("no open installation for %s", part)
	return repo.InstallationView{}
}

func checkWheelReplacementAndTransfer(t *testing.T, f garageFixture, ctx Context, host uuid.UUID, meter repo.MeterSummary, set, oldTire *repo.WheelItemView, setMount, tireMount repo.InstallationView) {
	t.Helper()
	const replaceDay, transferDay = "2025-01-22", "2025-01-24"
	newTire := wheelFixture(t, f, ctx, "Independent replacement tire", garage.WheelSpec{Kind: garage.TireKind, Size: "Recorded size"}, nil)
	boundary := wheelOdometer(t, f, ctx, host, meter, replaceDay, "22000")
	remove := wheelRemove(tireMount, replaceDay, 1)
	remove.RemovalReadings = []repo.InstallationReadingInput{boundary}
	fit := wheelFit(newTire.ItemID, set.ItemID, "rear_left", replaceDay, 1)
	fit.FitReadings = []repo.InstallationReadingInput{boundary}
	saveWheelFit(t, f, ctx, remove, fit)
	other := newGaragePartItem(t, f, ctx, "Second wheelset vehicle", 1)
	registerWheelVehicle(t, f, ctx, other.ID, wheelTestAutomobile)
	otherMeter := wheelCounter(t, f, ctx, other.ID, "km")
	transfer := wheelTransfer(setMount, other.ID, "", transferDay, 1)
	transfer.RemovalReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, ctx, host, meter, transferDay, "23000")}
	transfer.FitReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, ctx, other.ID, otherMeter, transferDay, "100")}
	saveWheelFit(t, f, ctx, transfer)
	wheelOdometer(t, f, ctx, other.ID, otherMeter, "2025-01-25", "300")
	for _, tc := range []struct {
		part uuid.UUID
		want string
	}{{set.ItemID, "9856.064"}, {oldTire.ItemID, "8046.72"}, {newTire.ItemID, "1809.344"}} {
		usage, err := f.svc.Garage.ComponentUsage(ctx, tc.part, garage.Distance, "", "km", usageTestNow)
		require.NoError(t, err)
		require.Equal(t, tc.want, usage.Known)
	}
}

func checkWheelVisitMeasurement(t *testing.T, f garageFixture, ctx Context, host, tireID uuid.UUID) {
	t.Helper()
	const day, corner = "2025-01-20", "rear_left"
	line := serviceLine("tire.measure", nil)
	line.Answers = map[string]garage.ServiceAnswer{"tread_depth": {Value: "4", Unit: "in_32"}}
	visit, err := f.svc.Garage.SaveServiceVisit(ctx, host, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: "Winter inspection", Date: day,
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
	}, false, usageTestNow)
	require.NoError(t, err)
	measurement := repo.WheelMeasurementInput{ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Position: corner,
		TireID: &tireID, LineID: &visit.Lines[0].ID, WheelObservation: garage.WheelObservation{
			At: garage.UsagePoint{Date: day, Order: 3}, Kind: garage.WheelTread, Value: "3.175", Unit: "mm", Location: "inner",
		}}
	stored, err := f.svc.Garage.SaveWheelMeasurement(ctx, host, uuid.Nil, measurement, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, &visit.ID, stored.VisitID)
	require.Equal(t, "127/40", stored.CanonicalValue)
	results, err := f.svc.Garage.WheelMeasurements(ctx, tireID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, results.Measurements, 1)
	require.Equal(t, stored.ID, results.Measurements[0].ID)
	measurement.Value, measurement.RequestKey, measurement.ExpectedRevision, measurement.Reason = "3.25", uuid.NewString(), stored.Revision, "Recheck"
	_, err = f.svc.Garage.SaveWheelMeasurement(ctx, host, stored.ID, measurement, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func checkNestedWheelWork(t *testing.T, f garageFixture, ctx Context, host, tire uuid.UUID) {
	t.Helper()
	const day = "2025-01-21"
	installs, err := f.svc.Garage.Installations(ctx, tire, uuid.Nil, 20)
	require.NoError(t, err)
	index := slices.IndexFunc(installs.Installations, func(row repo.InstallationView) bool { return row.Start.Date == day })
	require.NotEqual(t, -1, index)
	installation := installs.Installations[index]
	require.NotEqual(t, host, installation.HostID)
	line := serviceLine("tire.repair", nil)
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: tire, InstallationID: &installation.ID}
	visit, err := f.svc.Garage.SaveServiceVisit(ctx, host, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: "Repair mounted tire", Date: day,
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
	}, false, usageTestNow)
	require.NoError(t, err)
	work, err := f.svc.Garage.ComponentWork(ctx, tire, uuid.Nil, 20)
	require.NoError(t, err)
	require.Len(t, work.Work, 1)
	require.Equal(t, &visit.ID, work.Work[0].VisitID)
	line.LineID = &visit.Lines[0].ID
	_, err = f.svc.Garage.SaveServiceVisit(ctx, host, visit.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: visit.Revision}, Title: visit.Title, Date: "2025-01-25",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
	}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func checkPartialSetConcurrency(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	host := newGaragePartItem(t, f, ctx, "Track car", 1)
	registerWheelVehicle(t, f, ctx, host.ID, wheelTestAutomobile)
	front := wheelFixture(t, f, ctx, "Front pair", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four", Positions: []string{"front_left", "front_right"}}, nil)
	rear := wheelFixture(t, f, ctx, "Rear pair", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four", Positions: []string{"rear_left", "rear_right"}}, nil)
	contender := wheelFixture(t, f, ctx, "Spare front pair", front.WheelSpec, nil)
	saveWheelFit(t, f, ctx, wheelFit(rear.ItemID, host.ID, "", "2025-02-01", 1))
	results := make(chan error, 2)
	for _, part := range []uuid.UUID{front.ItemID, contender.ItemID} {
		go func() {
			_, err := f.svc.Garage.ChangeWheelFitment(ctx, repo.WheelFitmentInput{RequestKey: uuid.NewString(), ConfirmWarnings: true,
				Changes: []repo.WheelFitmentChange{wheelFit(part, host.ID, "", "2025-02-01", 1)}}, false, usageTestNow)
			results <- err
		}()
	}
	errs := []error{<-results, <-results}
	if errs[0] != nil {
		errs[0], errs[1] = errs[1], errs[0]
	}
	require.NoError(t, errs[0])
	require.ErrorIs(t, errs[1], garage.ErrInstallationConflict)
	page, err := f.svc.Garage.TireSets(ctx, host.ID, uuid.Nil, 100, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.Positions, 4)
	for _, position := range page.Positions {
		require.NotNil(t, position.SetID)
	}
	checkMountedSetsBeyondPage(t, f, ctx, host.ID, rear.ItemID)
	loose := wheelFixture(t, f, ctx, "Loose front tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	role, err := f.svc.Garage.SaveEquipmentRole(ctx, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Name: "Loose front left tire", Component: garage.TireKind, Position: "front_left",
	}, usageTestNow)
	require.NoError(t, err)
	_, err = f.svc.Garage.ChangeInstallations(ctx, repo.InstallationCommandInput{RequestKey: uuid.NewString(), Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: loose.ItemID, HostID: &host.ID, RoleID: &role.ID, At: garage.UsagePoint{Date: "2025-02-02", Order: 1}},
	}}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	vehicle, err := f.svc.Garage.Vehicle(ctx, host.ID, false, true)
	require.NoError(t, err)
	capabilities := vehicle.Profile.Capabilities
	capabilities.WheelLayout = "inline"
	_, err = f.svc.Garage.SaveVehicle(ctx, host.ID, repo.VehicleUpdate{Kind: wheelTestAutomobile, ExpectedRevision: vehicle.Profile.Revision, RequestKey: uuid.NewString(), Capabilities: &capabilities}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func checkMountedSetsBeyondPage(t *testing.T, f garageFixture, ctx Context, host, rear uuid.UUID) {
	t.Helper()
	// Place all candidates ahead of the UUIDv4 incumbents by ID so neither
	// currently mounted partial set can appear on the first candidate page.
	for index := byte(1); index <= 32; index++ {
		var id uuid.UUID
		id[15] = index
		candidate := newGaragePartItem(t, f, ctx, "Stored alternate car set", 1)
		require.NoError(t, f.client.GarageWheelItem.Create().SetID(id).SetItemID(candidate.ID).
			SetKind(garage.WheelSetKind).SetLayout("four").SetCoverage("front_left,front_right,rear_left,rear_right").Exec(ctx))
	}
	page, err := f.svc.Garage.TireSets(ctx, host, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.TireSets, 30)
	require.NotNil(t, page.NextCursor)
	require.Len(t, page.MountedSets, 2)
	require.True(t, slices.ContainsFunc(page.MountedSets, func(set repo.TireSetView) bool { return set.ItemID == rear }))
	for _, set := range page.TireSets {
		require.Nil(t, set.Mount)
	}
	for _, set := range page.MountedSets {
		require.NotNil(t, set.Mount)
		require.Equal(t, host, set.Mount.HostID)
		require.Len(t, set.Positions, 2)
	}
}

func checkStaggeredRotationWarning(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	set := wheelFixture(t, f, ctx, "Staggered street set", garage.WheelSpec{
		Kind: garage.WheelSetKind, Layout: "four", Size: "225/40R18", RearSize: "255/35R18",
	}, nil)
	positions := garage.FindWheelLayout("four").Positions
	var fitted []repo.WheelFitmentChange
	for _, position := range positions {
		tire := wheelFixture(t, f, ctx, "Reported matching tire", garage.WheelSpec{Kind: garage.TireKind, Size: "225/40R18"}, nil)
		fitted = append(fitted, wheelFit(tire.ItemID, set.ItemID, position, "2025-02-04", 1))
	}
	action := saveWheelFit(t, f, ctx, fitted...)
	rotation := repo.WheelFitmentInput{RequestKey: uuid.NewString(), Rotate: true}
	for i, entry := range fitted {
		rotation.Changes = append(rotation.Changes, wheelTransfer(wheelActionPart(t, action, entry.PartID), set.ItemID,
			positions[(i+2)%len(positions)], "2025-02-05", 1))
	}
	preview, err := f.svc.Garage.ChangeWheelFitment(ctx, rotation, true, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, preview.Warnings, "custom_rotation")
	_, err = f.svc.Garage.ChangeWheelFitment(ctx, rotation, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func checkBikeWheelsetChanges(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	host := newGaragePartItem(t, f, ctx, "Gravel bicycle", 1)
	registerWheelVehicle(t, f, ctx, host.ID, "bicycle")
	a := wheelFixture(t, f, ctx, "Original bicycle wheels", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "inline"}, nil)
	b := wheelFixture(t, f, ctx, "Alternate bicycle wheels", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "inline"}, nil)
	wheel := wheelFixture(t, f, ctx, "Gravel rear wheel", garage.WheelSpec{Kind: garage.WheelKind, Size: "622"}, nil)
	tire := wheelFixture(t, f, ctx, "Gravel rear tire", garage.WheelSpec{Kind: garage.TireKind, Size: "40-622"}, nil)
	tube := wheelFixture(t, f, ctx, "Gravel rear tube", garage.WheelSpec{Kind: garage.InnerTubeKind, Size: "40-622"}, nil)
	started := saveWheelFit(t, f, ctx, wheelFit(a.ItemID, host.ID, "", "2025-03-01", 1), wheelFit(wheel.ItemID, a.ItemID, "rear", "2025-03-01", 1),
		wheelFit(tire.ItemID, wheel.ItemID, garage.WheelNestedSlot, "2025-03-01", 1), wheelFit(tube.ItemID, tire.ItemID, garage.WheelNestedSlot, "2025-03-01", 1))
	swap := saveWheelFit(t, f, ctx, wheelRemove(wheelActionPart(t, started, a.ItemID), "2025-03-02", 1), wheelFit(b.ItemID, host.ID, "", "2025-03-02", 1))
	_, err := f.svc.Garage.ChangeWheelFitment(ctx, repo.WheelFitmentInput{RequestKey: uuid.NewString(), ConfirmWarnings: true,
		Changes: []repo.WheelFitmentChange{wheelFit(a.ItemID, host.ID, "", "2025-03-03", 1)}}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	saveWheelFit(t, f, ctx, wheelRemove(wheelActionPart(t, swap, b.ItemID), "2025-03-03", 1), wheelFit(a.ItemID, host.ID, "", "2025-03-03", 1))
	page, err := f.svc.Garage.TireSets(ctx, host.ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page.Positions, 2)
	require.Len(t, page.Positions[1].Mounted, 3)
	require.True(t, slices.ContainsFunc(page.Positions[1].Mounted, func(row repo.WheelPositionItemView) bool { return row.PartID == tube.ItemID }))
	checkDirectWheelContents(t, f, ctx, wheel.ItemID, tire.ItemID, tube.ItemID)
	tubeLine := serviceLine("inner_tube.replace", nil)
	tubeVisit, err := f.svc.Garage.SaveServiceVisit(ctx, host.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: "Inner tube replaced", Date: "2025-03-04",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{tubeLine},
	}, false, usageTestNow)
	require.NoError(t, err)
	frontWheel := wheelFixture(t, f, ctx, "Front wheel", garage.WheelSpec{Kind: garage.WheelKind}, nil)
	frontTire := wheelFixture(t, f, ctx, "Front tube-ready tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	saveWheelFit(t, f, ctx, wheelFit(frontWheel.ItemID, a.ItemID, "front", "2025-03-04", 1),
		wheelFit(frontTire.ItemID, frontWheel.ItemID, garage.WheelNestedSlot, "2025-03-04", 1))
	replacement := wheelFixture(t, f, ctx, "Replacement front tube", garage.WheelSpec{Kind: garage.InnerTubeKind}, nil)
	replacementFit := wheelFit(replacement.ItemID, frontTire.ItemID, garage.WheelNestedSlot, "2025-03-04", 2)
	replacementFit.FitLineID = &tubeVisit.Lines[0].ID
	saveWheelFit(t, f, ctx, replacementFit)
	line := serviceLine("tire_sealant.top_up", nil)
	line.Answers = map[string]garage.ServiceAnswer{"volume": {Value: "30", Unit: "ml"}}
	_, err = f.svc.Garage.SaveServiceVisit(ctx, host.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: "Sealant top up", Date: "2025-03-03",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line},
	}, false, usageTestNow)
	require.NoError(t, err)
}

func checkDirectWheelContents(t *testing.T, f garageFixture, ctx Context, wheel, tire, tube uuid.UUID) {
	t.Helper()
	for _, pair := range [][2]uuid.UUID{{wheel, tire}, {tire, tube}} {
		page, err := f.svc.Garage.TireSets(ctx, pair[0], uuid.Nil, 30, usageTestNow)
		require.NoError(t, err)
		require.Len(t, page.Positions, 1)
		slot := page.Positions[0]
		require.Equal(t, garage.WheelNestedSlot, slot.Position)
		require.Len(t, slot.Mounted, 1)
		require.Equal(t, pair[1], slot.Mounted[0].PartID)
		saveWheelFit(t, f, ctx, wheelRemove(slot.Mounted[0].InstallationView, "2025-03-05", 2))
		page, err = f.svc.Garage.TireSets(ctx, pair[0], uuid.Nil, 30, usageTestNow)
		require.NoError(t, err)
		require.Empty(t, page.Positions[0].Mounted)
	}
	foreign, _ := usageFixture(t, f)
	_, err := f.svc.Garage.TireSets(foreign, tire, uuid.Nil, 30, usageTestNow)
	require.Error(t, err)
}

func checkChangeoverPhysicalCoverage(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	const fitDay, visitDay = "2025-05-01", "2025-05-02"
	host := newGaragePartItem(t, f, ctx, "Partial coverage car", 1)
	registerWheelVehicle(t, f, ctx, host.ID, wheelTestAutomobile)
	front := wheelFixture(t, f, ctx, "Front coverage only", garage.WheelSpec{
		Kind: garage.WheelSetKind, Layout: "four", Positions: []string{"front_left", "front_right"},
	}, nil)
	rear := wheelFixture(t, f, ctx, "Rear coverage only", garage.WheelSpec{
		Kind: garage.WheelSetKind, Layout: "four", Positions: []string{"rear_left", "rear_right"},
	}, nil)
	frontTire := wheelFixture(t, f, ctx, "Front left coverage tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	rearTire := wheelFixture(t, f, ctx, "Rear right coverage tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	action := saveWheelFit(t, f, ctx, wheelFit(front.ItemID, host.ID, "", fitDay, 1), wheelFit(rear.ItemID, host.ID, "", fitDay, 1),
		wheelFit(frontTire.ItemID, front.ItemID, "front_left", fitDay, 1), wheelFit(rearTire.ItemID, rear.ItemID, "rear_right", fitDay, 1))
	frontMount := wheelActionPart(t, action, front.ItemID)
	goodTarget := wheelActionPart(t, action, frontTire.ItemID)
	wrongTarget := wheelActionPart(t, action, rearTire.ItemID)
	line := serviceLine("tire_set.changeover", nil)
	line.RoleID = frontMount.RoleID
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: wrongTarget.PartID, InstallationID: &wrongTarget.ID}
	in := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()},
		Title:          "Front-only changeover", Date: visitDay,
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown},
		Lines:       []repo.ServiceLineInput{line},
	}
	_, err := f.svc.Garage.SaveServiceVisit(ctx, host.ID, uuid.Nil, in, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: goodTarget.PartID, InstallationID: &goodTarget.ID}
	in.Lines = []repo.ServiceLineInput{line}
	visit, err := f.svc.Garage.SaveServiceVisit(ctx, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)

	// A stored association from before coverage validation must remain readable
	// and editable while the same date and physical evidence are retained.
	legacy := in
	legacy.RequestKey = uuid.NewString()
	line.PhysicalTarget = nil
	legacy.Lines = []repo.ServiceLineInput{line}
	legacyVisit, err := f.svc.Garage.SaveServiceVisit(ctx, host.ID, uuid.Nil, legacy, false, usageTestNow)
	require.NoError(t, err)
	lineID := legacyVisit.Lines[0].ID
	require.NoError(t, f.client.GarageServiceComponent.Create().SetGroupID(ctx.GID).SetLineID(lineID).
		SetPartID(wrongTarget.PartID).SetInstallationID(wrongTarget.ID).Exec(ctx))
	legacy.ServiceCommand = repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: legacyVisit.Revision}
	line.LineID = &lineID
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: wrongTarget.PartID, InstallationID: &wrongTarget.ID}
	legacy.Lines = []repo.ServiceLineInput{line}
	legacy.Notes = "Corrected legacy notes"
	updated, err := f.svc.Garage.SaveServiceVisit(ctx, host.ID, legacyVisit.ID, legacy, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, legacy.Notes, updated.Notes)
	legacy.ServiceCommand = repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: updated.Revision}
	legacy.Date = "2025-05-03"
	_, err = f.svc.Garage.SaveServiceVisit(ctx, host.ID, legacyVisit.ID, legacy, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	require.NotEqual(t, visit.ID, updated.ID)

	spare := wheelFixture(t, f, ctx, "Changeover evidence spare", garage.WheelSpec{Kind: garage.TireKind}, nil)
	checkBoundary := func(set uuid.UUID, position string) error {
		change := wheelFit(spare.ItemID, set, position, visitDay, 1)
		change.FitLineID = &visit.Lines[0].ID
		_, err := f.svc.Garage.ChangeWheelFitment(ctx, repo.WheelFitmentInput{
			RequestKey: uuid.NewString(), Changes: []repo.WheelFitmentChange{change},
		}, true, usageTestNow)
		return err
	}
	require.Error(t, checkBoundary(rear.ItemID, "rear_left"))
	require.NoError(t, checkBoundary(front.ItemID, "front_right"))
}

func checkWheelWarningMetadata(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	const day = "2025-04-02"
	const prefix = "Wheel fitment reviewed: made_up_warning"
	set := wheelFixture(t, f, ctx, "Loose warning fixture set", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four"}, nil)
	tire := wheelFixture(t, f, ctx, "Loose warning fixture tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	changes := []repo.WheelFitmentChange{wheelFit(tire.ItemID, set.ItemID, "front_left", day, 1)}
	in := repo.WheelFitmentInput{RequestKey: uuid.NewString(), Reason: strings.Repeat("x", 1000), Changes: changes, ConfirmWarnings: true}
	tooLong := in
	tooLong.Reason += "!"
	_, err := f.svc.Garage.ChangeWheelFitment(ctx, tooLong, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationInput)
	before, err := f.client.GarageInstallationAction.Query().Count(ctx)
	require.NoError(t, err)
	preview, err := f.svc.Garage.ChangeWheelFitment(ctx, in, true, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []string{garage.WheelWarningUnverified}, preview.Warnings)
	afterPreview, err := f.client.GarageInstallationAction.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, before, afterPreview)

	saved, err := f.svc.Garage.ChangeWheelFitment(ctx, in, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, preview.Warnings, saved.Warnings)
	action, err := f.client.GarageInstallationAction.Get(ctx, *saved.ID)
	require.NoError(t, err)
	require.Equal(t, in.Reason, action.Reason)
	require.NotNil(t, action.WheelWarnings)
	require.JSONEq(t, `["fitment_unverified"]`, *action.WheelWarnings)

	removed := wheelRemove(wheelActionPart(t, saved, tire.ItemID), "2025-04-03", 1)
	cleared, err := f.svc.Garage.ChangeWheelFitment(ctx, repo.WheelFitmentInput{
		RequestKey: uuid.NewString(), Reason: prefix, Changes: []repo.WheelFitmentChange{removed},
	}, false, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, cleared.Warnings)
	action, err = f.client.GarageInstallationAction.Get(ctx, *cleared.ID)
	require.NoError(t, err)
	require.Equal(t, prefix, action.Reason)
	require.NotNil(t, action.WheelWarnings)
	require.Equal(t, "[]", *action.WheelWarnings)

	legacy := in
	legacy.RequestKey, legacy.Reason = uuid.NewString(), prefix
	host := newGaragePartItem(t, f, ctx, "Legacy action host", 1)
	part := newGaragePartItem(t, f, ctx, "Legacy action part", 1)
	old, err := f.svc.Garage.ChangeInstallations(ctx, repo.InstallationCommandInput{
		RequestKey: uuid.NewString(), Reason: prefix,
		Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, HostID: &host.ID, PartID: part.ID,
			At: garage.UsagePoint{Date: day, Order: 1}}},
	}, false, usageTestNow)
	require.NoError(t, err)
	id, err := f.svc.Garage.usageCommand(ctx, usageTestNow, "wheel_fitment_change", legacy.RequestKey, legacy, func(*ent.Tx) (uuid.UUID, error) {
		return *old.ID, nil
	})
	require.NoError(t, err)
	_, err = f.repos.Garage.WheelFitment(ctx, ctx.GID, id, false)
	require.True(t, ent.IsNotFound(err), "%v", err)
	replayed, err := f.svc.Garage.ChangeWheelFitment(ctx, legacy, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, &id, replayed.ID)
	require.Empty(t, replayed.Warnings)
	mismatch := legacy
	mismatch.Reason += " with distinct intent"
	_, err = f.svc.Garage.ChangeWheelFitment(ctx, mismatch, false, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)
	foreign := ctx
	foreign.UID = uuid.New()
	_, err = f.svc.Garage.ChangeWheelFitment(foreign, legacy, false, usageTestNow)
	require.Error(t, err)
	_, err = f.svc.Garage.ChangeWheelFitment(ctx, legacy, false, usageTestNow.Add(31*24*time.Hour))
	require.Error(t, err)
}

func checkWheelArchiveAndWipe(t *testing.T, f garageFixture, ctx Context, set *repo.WheelItemView) {
	t.Helper()
	destination, err := f.repos.Groups.GroupCreate(ctx, "Restored wheels", ctx.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(ctx, ctx.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(ctx, job.ID, ctx.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	archive, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(key), archive, nil))
	importJob, err := f.repos.Exports.CreateImport(ctx, destination.ID, key, int64(len(archive)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(ctx, destination.ID, ctx.UID, importJob.ID)
	result, err := f.repos.Exports.Get(ctx, destination.ID, importJob.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	actions, err := f.client.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(destination.ID),
		garageinstallationaction.Reason("Wheel fitment reviewed: made_up_warning"), garageinstallationaction.WheelWarningsNotNil()).All(ctx)
	require.NoError(t, err)
	require.Len(t, actions, 1)
	require.Equal(t, "[]", *actions[0].WheelWarnings)
	original, err := f.client.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(ctx.GID),
		garageinstallationaction.Reason(actions[0].Reason), garageinstallationaction.WheelWarningsEQ("[]")).OnlyID(ctx)
	require.NoError(t, err)
	require.NotEqual(t, original, actions[0].ID)

	oldGroup, err := f.repos.Groups.GroupCreate(ctx, "Restored version 22 wheels", ctx.UID)
	require.NoError(t, err)
	oldScope := ctx
	oldScope.GID = oldGroup.ID
	oldZip := garageArchiveForVersion(t, archive, attachmentOrganizationArchiveVersion)
	oldJob := importReminderFixture(t, f, oldScope, oldZip)
	require.Equal(t, "completed", oldJob.Status, oldJob.Error)
	oldActions, err := f.client.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(oldGroup.ID),
		garageinstallationaction.Reason(actions[0].Reason)).All(oldScope)
	require.NoError(t, err)
	require.Len(t, oldActions, 2)
	for _, row := range oldActions {
		require.Nil(t, row.WheelWarnings)
		require.Equal(t, actions[0].Reason, row.Reason)
	}
	copyOfSet, err := f.client.Entity.Query().Where(entity.Name(set.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(ctx)
	require.NoError(t, err)
	dest := ctx
	dest.GID = destination.ID
	view, err := f.svc.Garage.WheelItem(dest, copyOfSet.ID)
	require.NoError(t, err)
	require.NotEqual(t, set.ItemID, view.ItemID)
	require.Equal(t, set.WheelSpec, view.WheelSpec)
	_, err = f.svc.Garage.WheelItem(ctx, copyOfSet.ID)
	require.Error(t, err)
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(dest, dest.GID, copyOfSet.ID, true), repo.ErrPartsHistory)
	_, err = f.repos.Entities.WipeInventory(dest, dest.GID, false, false, true)
	require.NoError(t, err)
	_, err = f.svc.Garage.WheelItem(dest, copyOfSet.ID)
	require.Error(t, err)
	_, err = f.svc.Garage.WheelItem(ctx, set.ItemID)
	require.NoError(t, err)
}

func TestWheelArchiveWarningMetadataShape(t *testing.T) {
	require.NoError(t, validateWheelArchiveAction(attachmentOrganizationArchiveVersion, map[string]any{"kind": "change"}))
	require.Error(t, validateWheelArchiveAction(attachmentOrganizationArchiveVersion, map[string]any{"kind": "change", "wheel_warnings": "[]"}))
	for _, value := range []any{nil, "[]", `["fitment_unverified","custom_rotation"]`} {
		require.NoError(t, validateWheelArchiveAction(ExportSchemaVersion, map[string]any{"kind": "change", "wheel_warnings": value}))
	}
	for _, value := range []any{`["fitment_unverified","fitment_unverified"]`, `["unexpected"]`, "null", 1, map[string]any{}} {
		require.Error(t, validateWheelArchiveAction(ExportSchemaVersion, map[string]any{"kind": "change", "wheel_warnings": value}))
	}
	require.Error(t, validateWheelArchiveAction(ExportSchemaVersion, map[string]any{"kind": "undo", "wheel_warnings": "[]"}))
}
