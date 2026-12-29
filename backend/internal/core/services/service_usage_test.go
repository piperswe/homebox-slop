package services

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagecorrectionlink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const testOdometerLabel = "Odometer"

var usageTestNow = time.Date(2026, 12, 26, 2, 0, 0, 0, time.UTC)

func usageFixture(t *testing.T, f garageFixture) (Context, repo.EntityOut) {
	t.Helper()
	ctx := t.Context()
	group, err := f.repos.Groups.GroupCreate(ctx, "Usage household", uuid.Nil)
	require.NoError(t, err)
	owner, err := f.repos.Users.Create(ctx, repo.UserCreate{
		Name: "Fixture owner", Email: uuid.NewString() + "@example.test", DefaultGroupID: group.ID, IsOwner: true,
	})
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(ctx, group.ID, repo.GroupUpdate{
		Name: group.Name, Currency: group.Currency, Garage: &repo.GarageSettingsUpdate{
			Enabled: new(true), TimeZone: new("America/Chicago"),
		},
	})
	require.NoError(t, err)
	itemType, err := f.repos.EntityTypes.GetDefault(ctx, group.ID, false)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, group.ID, repo.EntityCreate{Name: "Generator", Quantity: 1, EntityTypeID: itemType.ID})
	require.NoError(t, err)
	return Context{Context: ctx, GID: group.ID, UID: owner.ID, User: &owner}, item
}

func testCounterReading(itemID, meterID uuid.UUID, date, value, unit, key string) repo.UsageReadingChange {
	return repo.UsageReadingChange{
		ItemID: itemID, MeterID: meterID,
		Update: repo.ReadingUpdate{
			RequestKey: key,
			UsageObservation: garage.UsageObservation{
				At: garage.UsagePoint{Date: date, Order: 1}, RawValue: value, Unit: unit,
			},
		},
	}
}

func TestUsagePersistenceDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, upgrade := range []bool{false, true} {
			name := dialect + "-fresh"
			if upgrade {
				name = dialect + "-upgrade"
			}
			t.Run(name, func(t *testing.T) {
				dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
				f := usageMigrationFixture(t, dialect, dsn, upgrade)
				sc, item := usageFixture(t, f)
				meter, corrected := checkUsageLifecycle(t, f, sc, item)
				checkUsageRestore(t, f, sc, item, meter.ID, corrected.ID)
			})
		}
	}
}

func usageMigrationFixture(t *testing.T, dialect, dsn string, upgrade bool) garageFixture {
	t.Helper()
	if !upgrade {
		return newGarageFixture(t, dialect, dsn, 0)
	}
	var itemID uuid.UUID
	var priorContext Context
	fixture := newGarageFixtureFrom(t, dialect, dsn, vehicleProfilesVersion, func(f garageFixture) {
		var item repo.EntityOut
		priorContext, item = usageFixture(t, f)
		itemID = item.ID
		// Seed a profile using the schema available to M1 before running later migrations.
		kind, _ := garage.Definitions().Kind("motorcycle")
		capabilities := kind.Defaults
		err := f.client.VehicleProfile.Create().SetEntityID(itemID).SetKind(kind.Key).
			SetDefinitionVersion(kind.Version).SetRevision(1).SetVin("1M8GDM9AXKP042788").
			SetIdentifierFormat(capabilities.IdentifierFormat).SetWheelLayout(capabilities.WheelLayout).
			SetPropulsion(capabilities.Propulsion).SetFinalDrive(capabilities.FinalDrive).
			SetSuspension(capabilities.Suspension).SetBattery(capabilities.Battery).
			SetRegistration(capabilities.Registration).SetDistanceUnit(capabilities.DistanceUnit).
			SetRidingHours(capabilities.RidingHours).Exec(repo.FixtureCtx(priorContext))
		require.NoError(t, err)
	})
	profile, err := fixture.svc.Garage.Vehicle(priorContext, itemID, true, true)
	require.NoError(t, err)
	require.Equal(t, "1M8GDM9AXKP042788", profile.Profile.Identifiers.VIN)
	meters, err := fixture.svc.Garage.Meters(priorContext, itemID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, meters.Meters)
	return fixture
}

func checkUsageLifecycle(t *testing.T, f garageFixture, sc Context, item repo.EntityOut) (repo.MeterSummary, repo.ReadingView) {
	t.Helper()
	service := f.svc.Garage
	settings := repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{
			Name: "Engine hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h", PriorKnown: true,
		},
		RequestKey: "meter",
	}
	meter, err := service.SaveMeter(sc, item.ID, uuid.Nil, settings, usageTestNow)
	require.NoError(t, err)
	meters, err := service.Meters(sc, item.ID, uuid.Nil, 1, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "2026-12-25", meters.Today)
	require.Equal(t, []repo.MeterSummary{meter}, meters.Meters)

	first := testCounterReading(item.ID, meter.ID, "2026-09-01", "10", "h", "first")
	first.Update.SourceKey = "sheet-row-1"
	start, err := service.RecordReading(sc, first, usageTestNow)
	require.NoError(t, err)
	duplicate := first
	duplicate.Update.RequestKey = "different-request"
	duplicate.Update.At.Date = "2026-09-02"
	_, err = service.RecordReading(sc, duplicate, usageTestNow)
	require.ErrorIs(t, err, repo.ErrUsageSource)

	last := testCounterReading(item.ID, meter.ID, "2026-10-01", "40", "h", "last")
	final, err := service.RecordReading(sc, last, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "40", final.Known)
	mid := testCounterReading(item.ID, meter.ID, "2026-09-15", "1800", "min", "backfill")
	same, err := service.PreviewReading(sc, mid, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "30", same.Known)
	backfill, err := service.RecordReading(sc, mid, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "30", backfill.Known)
	lower := testCounterReading(item.ID, meter.ID, "2026-09-16", "20", "h", "invalid")
	_, err = service.RecordReading(sc, lower, usageTestNow)
	require.ErrorIs(t, err, garage.ErrUsageInput)

	correction := mid
	correction.ReadingID = backfill.ID
	correction.Update.ExpectedRevision = backfill.Revision
	correction.Update.Reason = "Checked the generator log"
	correction.Update.RawValue = "1795"
	correction.Update.RequestKey = "correction"
	corrected, err := service.RecordReading(sc, correction, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "1795", corrected.RawValue)
	retry, err := service.RecordReading(sc, correction, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, corrected, retry)
	correction.Update.RequestKey = "stale-correction"
	_, err = service.RecordReading(sc, correction, usageTestNow)
	require.ErrorIs(t, err, repo.ErrUsageRevision)
	corrections, err := service.ReadingCorrections(sc, item.ID, meter.ID, corrected.ID, uuid.Nil, 1)
	require.NoError(t, err)
	require.Len(t, corrections.Corrections, 1)
	require.Equal(t, "1800", corrections.Corrections[0].Before.RawValue)
	require.Equal(t, "1795", corrections.Corrections[0].After.RawValue)
	require.Equal(t, "Fixture owner", corrections.Corrections[0].Actor)

	usage, err := service.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 1, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, final.ID, usage.Readings[0].ID)
	require.Equal(t, "125", usage.Forecast.EstimatedKnown)
	require.NotNil(t, usage.NextCursor)
	second, err := service.MeterHistory(sc, item.ID, meter.ID, *usage.NextCursor, 2, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{corrected.ID, start.ID}, []uuid.UUID{second.Readings[0].ID, second.Readings[1].ID})

	replacement := testCounterReading(item.ID, meter.ID, "2026-10-05", "2", "h", "replacement")
	replacement.Update.Transition = &garage.CounterTransition{Kind: garage.Replacement, Unit: "h", PriorFinal: "43", NewStart: "0"}
	opened := concurrentUsageRetry(t, f, sc, replacement)
	require.Equal(t, "45", opened.Known)
	require.NotEqual(t, start.SegmentID, opened.SegmentID)
	alias := replacement
	alias.Update.RawValue = "3"
	_, err = service.RecordReading(sc, alias, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)

	settings.ExpectedRevision, settings.RequestKey, settings.DisplayUnit = meter.Revision, "display-minutes", "min"
	display, err := service.SaveMeter(sc, item.ID, meter.ID, settings, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "min", display.DisplayUnit)
	minutes, err := service.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "120", minutes.Latest.Display)
	require.Equal(t, "2", minutes.Latest.RawValue)
	require.Equal(t, "h", minutes.Latest.Unit)

	other, err := f.repos.Groups.GroupCreate(sc, "Different collection", sc.UID)
	require.NoError(t, err)
	wrong := sc
	wrong.GID = other.ID
	_, err = service.MeterHistory(wrong, item.ID, meter.ID, uuid.Nil, 1, usageTestNow)
	require.True(t, ent.IsNotFound(err))
	require.ErrorIs(t, f.repos.Entities.DeleteByGroup(sc, sc.GID, item.ID), repo.ErrGarageDelete)
	preview, err := f.repos.Entities.DeletionPreview(sc, sc.GID, item.ID)
	require.NoError(t, err)
	require.Equal(t, 1, preview.UsageMeters)
	require.Equal(t, 4, preview.UsageReadings)
	require.Equal(t, 1, preview.GarageCorrections)
	return meter, corrected
}

func concurrentUsageRetry(t *testing.T, f garageFixture, sc Context, change repo.UsageReadingChange) repo.ReadingView {
	t.Helper()
	type result struct {
		reading repo.ReadingView
		err     error
	}
	responses := make(chan result, 2)
	for range 2 {
		go func() {
			recorded, err := f.svc.Garage.RecordReading(sc, change, usageTestNow)
			responses <- result{recorded, err}
		}()
	}
	a, b := <-responses, <-responses
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Equal(t, a.reading, b.reading)
	return a.reading
}

func checkUsageRestore(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, meterID, correctedID uuid.UUID) {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(sc, "Restore usage", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	restore := func(data []byte) repo.ExportOut {
		t.Helper()
		key := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), data, nil))
		importJob, err := f.repos.Exports.CreateImport(sc, dst.ID, key, int64(len(data)), "")
		require.NoError(t, err)
		f.svc.Exports.RunImport(sc, dst.ID, sc.UID, importJob.ID)
		result, err := f.repos.Exports.Get(sc, dst.ID, importJob.ID)
		require.NoError(t, err)
		return result
	}
	invalid := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name != "usage_readings.json" {
			return data
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(data, &rows))
		rows[0]["normalized_value"] = "99999999"
		out, err := json.Marshal(rows)
		require.NoError(t, err)
		return out
	})
	require.Contains(t, restore(invalid).Error, "invalid stored usage history")
	ready, err := f.svc.Exports.IsGroupReadyForImport(sc, dst.ID)
	require.NoError(t, err)
	require.True(t, ready)
	result := restore(raw)
	require.Equal(t, "completed", result.Status, result.Error)

	restoredCtx := sc
	restoredCtx.GID = dst.ID
	restoredItem, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	meters, err := f.svc.Garage.Meters(restoredCtx, restoredItem.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Len(t, meters.Meters, 1)
	restoredMeter := meters.Meters[0]
	require.NotEqual(t, meterID, restoredMeter.ID)
	require.Equal(t, "min", restoredMeter.DisplayUnit)
	history, err := f.svc.Garage.MeterHistory(restoredCtx, restoredItem.ID, restoredMeter.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Len(t, history.Readings, 4)
	require.Equal(t, "2700", history.Latest.Known)
	require.NotEqual(t, correctedID, history.Readings[2].ID)
	audit, err := f.svc.Garage.ReadingCorrections(restoredCtx, restoredItem.ID, restoredMeter.ID, history.Readings[2].ID, uuid.Nil, 30)
	require.NoError(t, err)
	require.Len(t, audit.Corrections, 1)
	require.True(t, audit.Corrections[0].Historical)
	require.Equal(t, "Checked the generator log", audit.Corrections[0].Reason)

	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(restoredCtx, dst.ID, restoredItem.ID, true))
	left, err := f.client.UsageMeter.Query().Where(usagemeter.ID(restoredMeter.ID)).Exist(sc)
	require.NoError(t, err)
	require.False(t, left)
	readings, err := f.client.UsageReading.Query().Where(usagereading.MeterID(restoredMeter.ID)).Count(sc)
	require.NoError(t, err)
	require.Zero(t, readings)
	audits, err := f.client.UsageCorrectionLink.Query().Where(usagecorrectionlink.ID(audit.Corrections[0].ID)).Count(sc)
	require.NoError(t, err)
	require.Zero(t, audits)
}

func TestUsageCollectionPauseKeepsReadsAvailable(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	sc, item := usageFixture(t, f)
	meter, err := f.svc.Garage.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{Name: "Counter", Dimension: garage.Cycles, Mode: garage.Counter, DisplayUnit: "cycles"},
		RequestKey:    "meter",
	}, usageTestNow)
	require.NoError(t, err)
	group, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: group.Name, Currency: group.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: new(false)},
	})
	require.NoError(t, err)
	change := testCounterReading(item.ID, meter.ID, "2026-12-25", "35", "cycles", "reading")
	_, err = f.svc.Garage.RecordReading(sc, change, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageDisabled)
	out, err := f.svc.Garage.Meters(sc, item.ID, uuid.Nil, 1, usageTestNow)
	require.NoError(t, err)
	require.False(t, out.CanWrite)
	require.Len(t, out.Meters, 1)
	paused := New(f.repos, WithGarageConfig(config.GarageConf{EmergencyStop: true}))
	_, err = paused.Garage.PreviewReading(sc, change, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageEmergencyStop)
}

func TestUsageForecastFollowsItemLifecycle(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			history := lifecycleUsageMeter(t, f, sc, item.ID, "confirmed reading rate", nil)
			override := lifecycleUsageMeter(t, f, sc, item.ID, "annual override", new("72.5"))

			check := func(want garage.Lifecycle) {
				t.Helper()
				actual, err := f.svc.Garage.Meters(sc, item.ID, uuid.Nil, 30, usageTestNow)
				require.NoError(t, err)
				require.Equal(t, want, actual.Lifecycle)
				assertUsageLifecycle(t, f, sc, item.ID, history, want, "confirmed_history")
				assertUsageLifecycle(t, f, sc, item.ID, override, want, "annual_override")
			}
			check(garage.Active)

			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
			check(garage.Archived)
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
			check(garage.Active)

			update := repo.EntityUpdate{ID: item.ID, Name: item.Name, Quantity: item.Quantity, EntityTypeID: item.EntityType.ID,
				SoldDate: types.Date(time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC))}
			_, err := f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
			require.NoError(t, err)
			check(garage.Former)
			update.SoldDate = types.Date{}
			_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
			require.NoError(t, err)
			check(garage.Active)
		})
	}
}

func lifecycleUsageMeter(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, name string, annual *string) repo.UsagePage {
	t.Helper()
	meter, err := f.svc.Garage.SaveMeter(sc, itemID, uuid.Nil, repo.MeterUpdate{
		MeterSettings: repo.MeterSettings{Name: name, Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h", AnnualUse: annual},
		RequestKey:    "create " + name,
	}, usageTestNow)
	require.NoError(t, err)
	older := testCounterReading(itemID, meter.ID, "2026-06-01", "100", "h", "older "+name)
	first, err := f.svc.Garage.RecordReading(sc, older, usageTestNow)
	require.NoError(t, err)
	latest := testCounterReading(itemID, meter.ID, "2026-08-05", "140", "h", "latest "+name)
	_, err = f.svc.Garage.RecordReading(sc, latest, usageTestNow)
	require.NoError(t, err)
	older.ReadingID = first.ID
	older.Update.RequestKey = "correction " + name
	older.Update.ExpectedRevision = first.Revision
	older.Update.Reason = "Checked original record"
	older.Update.RawValue = "105"
	_, err = f.svc.Garage.RecordReading(sc, older, usageTestNow)
	require.NoError(t, err)
	out, err := f.svc.Garage.MeterHistory(sc, itemID, meter.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	return out
}

func assertUsageLifecycle(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, prior repo.UsagePage, want garage.Lifecycle, basis string) {
	t.Helper()
	page, err := f.svc.Garage.MeterHistory(sc, itemID, prior.Meter.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, want, page.Lifecycle)
	require.Equal(t, prior.Meter, page.Meter)
	require.Equal(t, prior.Latest, page.Latest)
	require.Equal(t, prior.Readings, page.Readings)
	audit, err := f.svc.Garage.ReadingCorrections(sc, itemID, prior.Meter.ID, page.Readings[1].ID, uuid.Nil, 30)
	require.NoError(t, err)
	require.Len(t, audit.Corrections, 1)
	require.Equal(t, "105", audit.Corrections[0].After.RawValue)
	if want == garage.Active {
		require.NotNil(t, page.Forecast)
		require.Equal(t, basis, page.Forecast.Basis)
		require.True(t, page.Stale)
		return
	}
	require.Nil(t, page.Forecast)
	require.False(t, page.Stale)
}

func TestUsageAnnualOverrideEditsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			service := f.svc.Garage
			update := repo.MeterUpdate{
				MeterSettings: repo.MeterSettings{Name: "Engine hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
				RequestKey:    "annual override fixture",
			}
			meter, err := service.SaveMeter(sc, item.ID, uuid.Nil, update, usageTestNow)
			require.NoError(t, err)
			_, err = service.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-08-05", "100", "h", "engine hours"), usageTestNow)
			require.NoError(t, err)
			for _, tc := range []struct {
				name, unit string
				update     *string
				want       *string
			}{
				{"set annual override", "h", new("60"), new("60")},
				{"convert without editing", "min", nil, new("3600")},
				{"change annual override", "min", new("90"), new("90")},
				{"clear annual override", "min", new(""), nil},
			} {
				t.Run(tc.name, func(t *testing.T) {
					update.RequestKey, update.ExpectedRevision = tc.name, meter.Revision
					update.DisplayUnit, update.AnnualUse = tc.unit, tc.update
					saved, err := service.SaveMeter(sc, item.ID, meter.ID, update, usageTestNow)
					require.NoError(t, err)
					meter = saved
					require.Equal(t, tc.want, saved.AnnualUse)
					history, err := service.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 30, usageTestNow)
					require.NoError(t, err)
					require.Equal(t, tc.want, history.Meter.AnnualUse)
					if tc.want == nil {
						require.Nil(t, history.Forecast)
					} else {
						require.NotNil(t, history.Forecast)
						require.Equal(t, "annual_override", history.Forecast.Basis)
						require.Equal(t, *tc.want, history.Forecast.AnnualUse)
					}
				})
			}
		})
	}
}
