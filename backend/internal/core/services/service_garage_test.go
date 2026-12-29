package services

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecommandreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type garageFixture struct {
	client  *ent.Client
	repos   *repo.AllRepos
	svc     *AllServices
	restart func() garageFixture
}

const (
	preGarageVersion       int64 = 20261230000001
	garageM0Version        int64 = 20261231000004
	vehicleProfilesVersion int64 = 20261231000005
)

func newGarageFixture(t *testing.T, dialect, pgDSN string, upgradeFrom int64) garageFixture {
	t.Helper()
	return newGarageFixtureFrom(t, dialect, pgDSN, upgradeFrom, nil)
}

func newGarageFixtureFrom(t *testing.T, dialect, pgDSN string, upgradeFrom int64, seed func(garageFixture)) garageFixture {
	t.Helper()
	return newGarageFixtureWithDB(t, dialect, pgDSN, upgradeFrom, seed, sql.Open)
}

func newGarageFixtureWithDB(t *testing.T, dialect, pgDSN string, upgradeFrom int64, seed func(garageFixture), openDB func(string, string) (*sql.DB, error)) garageFixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	driver, dsn := config.DriverSqlite3, "file:"+filepath.Join(root, "test.db")+"?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite"
	if dialect == config.DriverPostgres {
		if pgDSN == "" {
			t.Skip("set HOMEBOX_TEST_GARAGE_POSTGRES_DSN to a disposable PostgreSQL server with a CREATEDB role")
		}
		driver = "pgx"
		admin, err := sql.Open(driver, pgDSN)
		require.NoError(t, err)
		t.Cleanup(func() { _ = admin.Close() })
		database := "garage_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = admin.ExecContext(ctx, "CREATE DATABASE "+database)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := admin.ExecContext(ctx, "DROP DATABASE "+database)
			assert.NoError(t, err)
		})
		parsed, err := url.Parse(pgDSN)
		require.NoError(t, err)
		parsed.Path = "/" + database
		dsn = parsed.String()
	}
	open := func() *sql.DB {
		db, err := openDB(driver, dsn)
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		if dialect == config.DriverSqlite3 {
			// Export and import must work even when this pool has one connection.
			db.SetMaxOpenConns(1)
		}
		return db
	}
	db := open()
	fs, err := migrations.Migrations(dialect)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(dialect))
	priorID := uuid.New()
	usesCurrentSeed := seed != nil || upgradeFrom == garageM0Version
	if usesCurrentSeed {
		// Seed through the current Ent schema, then materialize the historical
		// schema before exercising the application's forward migration path.
		require.NoError(t, goose.Up(db, dialect))
	}
	if upgradeFrom != 0 {
		if !usesCurrentSeed {
			require.NoError(t, goose.UpTo(db, dialect, upgradeFrom))
		}
		q := rebindPlaceholders("INSERT INTO groups (id, name, currency, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", dialect)
		_, err = db.ExecContext(ctx, q, priorID, "Preexisting household", "cad", time.Now(), time.Now())
		require.NoError(t, err)
	}
	storage := config.Storage{ConnString: "file://" + root}
	var buildFixture func(*sql.DB) garageFixture
	buildFixture = func(db *sql.DB) garageFixture {
		drv := entsql.OpenDB(strings.TrimSuffix(dialect, "3"), db)
		client := ent.NewClient(ent.Driver(drv))
		repos := repo.New(client, nil, storage, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
		svc := New(repos, WithExportPlumbing(nil, client, storage, "mem://{{ .Topic }}", dialect))
		return garageFixture{client: client, repos: repos, svc: svc, restart: func() garageFixture {
			require.NoError(t, svc.Exports.Shutdown(ctx))
			require.NoError(t, client.Close())
			next := open()
			require.NoError(t, goose.Up(next, dialect))
			return buildFixture(next)
		}}
	}
	fixture := buildFixture(db)
	client, repos := fixture.client, fixture.repos
	var priorItemID, priorCorrectionID, priorClaimID uuid.UUID
	claimToken := uuid.New()
	if upgradeFrom == garageM0Version {
		item, err := repos.Entities.Create(ctx, priorID, repo.EntityCreate{Name: "Existing Garage inventory", Quantity: 1})
		require.NoError(t, err)
		priorItemID = item.ID
		correction, err := client.GarageCorrection.Create().SetEntityID(priorItemID).
			SetActorLabel("Household").SetReason("Existing correction").SetOldValue("old").SetNewValue("corrected").Save(ctx)
		require.NoError(t, err)
		priorCorrectionID = correction.ID
		claim, err := client.AttachmentCleanupJob.Create().SetPath("attachments/existing-claim").
			SetRunAfter(time.Now().Add(time.Hour)).SetClaimToken(claimToken).Save(ctx)
		require.NoError(t, err)
		priorClaimID = claim.ID
	}
	if seed != nil {
		seed(fixture)
	}

	if upgradeFrom != 0 {
		if usesCurrentSeed {
			require.NoError(t, goose.DownTo(db, dialect, upgradeFrom))
		}
		version, err := goose.GetDBVersion(db)
		require.NoError(t, err)
		require.Equal(t, upgradeFrom, version)
	}

	// Use the application's plain Goose Up path, with no allowance for missing
	// migrations below the recorded M0 version.
	require.NoError(t, goose.Up(db, dialect))
	version, err := goose.GetDBVersion(db)
	require.NoError(t, err)
	require.GreaterOrEqual(t, version, vehicleProfilesVersion)

	if upgradeFrom != 0 {
		original, err := repos.Groups.GroupByID(ctx, priorID)
		require.NoError(t, err)
		assert.Equal(t, "CAD", original.Currency)
		assert.Equal(t, repo.GarageSettings{TimeZone: "UTC", RemindersPaused: true}, original.Garage)
	}
	if upgradeFrom == garageM0Version {
		item, err := repos.Entities.GetOneByGroup(ctx, priorID, priorItemID)
		require.NoError(t, err)
		assert.Equal(t, "Existing Garage inventory", item.Name)
		correction, err := client.GarageCorrection.Get(ctx, priorCorrectionID)
		require.NoError(t, err)
		assert.Equal(t, priorItemID, correction.EntityID)
		assert.Equal(t, "corrected", correction.NewValue)
		claim, err := client.AttachmentCleanupJob.Get(ctx, priorClaimID)
		require.NoError(t, err)
		require.NotNil(t, claim.ClaimToken)
		assert.Equal(t, claimToken, *claim.ClaimToken)
	}
	return fixture
}

func TestGarageArchiveDatabaseParity(t *testing.T) {
	cases := []struct {
		name, dialect string
		upgradeFrom   int64
	}{
		{"sqlite-fresh", config.DriverSqlite3, 0},
		{"sqlite-upgrade", config.DriverSqlite3, preGarageVersion},
		{"sqlite-m0-upgrade", config.DriverSqlite3, garageM0Version},
		{"postgres-fresh", config.DriverPostgres, 0},
		{"postgres-upgrade", config.DriverPostgres, preGarageVersion},
		{"postgres-m0-upgrade", config.DriverPostgres, garageM0Version},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newGarageFixture(t, tc.dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), tc.upgradeFrom)
			checkGarageRoundTrip(t, fixture)
		})
	}
}

func checkGarageRoundTrip(t *testing.T, f garageFixture) {
	t.Helper()
	ctx := context.Background()
	src, err := f.repos.Groups.GroupCreate(ctx, "Source garage", uuid.Nil)
	require.NoError(t, err)
	owner, err := f.repos.Users.Create(ctx, repo.UserCreate{
		Name: "Fixture owner", Email: uuid.NewString() + "@example.test", DefaultGroupID: src.ID, IsOwner: true,
	})
	require.NoError(t, err)
	src, err = f.repos.Groups.PatchGroupSettings(ctx, src.ID, repo.GroupSettingsPatch{Currency: new("EUR")})
	require.NoError(t, err)
	dst, err := f.repos.Groups.GroupCreate(ctx, "Destination", owner.ID)
	require.NoError(t, err)
	itemType, err := f.repos.EntityTypes.GetDefault(ctx, src.ID, false)
	require.NoError(t, err)
	rootTag, err := f.repos.Tags.Create(ctx, src.ID, repo.TagCreate{Name: "Vehicles"})
	require.NoError(t, err)
	_, err = f.repos.Tags.UpdateByGroup(ctx, src.ID, repo.TagUpdate{ID: rootTag.ID, Name: rootTag.Name, IsVehicle: new(true)})
	require.NoError(t, err)
	childTag, err := f.repos.Tags.Create(ctx, src.ID, repo.TagCreate{Name: "Cars", ParentID: rootTag.ID})
	require.NoError(t, err)

	items := make(map[string]repo.EntityOut)
	for _, name := range []string{"Unvalued car", "Untagged car", "Chain-drive motorcycle", "Bicycle without odometer", "Household drill", "Generator", "Sold car"} {
		item, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{
			Name: name, Quantity: 1, EntityTypeID: itemType.ID,
		})
		require.NoError(t, err)
		items[name] = item
	}
	car := items["Unvalued car"]
	_, err = f.client.Entity.UpdateOneID(car.ID).AddTagIDs(childTag.ID).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	_, err = f.client.Entity.UpdateOneID(items["Sold car"].ID).SetSoldDate(time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	drill := items["Household drill"]
	now := time.Date(2026, 12, 25, 13, 12, 11, 0, time.UTC)
	date := types.DateFromTime(now)
	_, err = f.repos.MaintEntry.Create(ctx, src.ID, drill.ID, repo.MaintenanceEntryCreate{Name: "Scheduled check", ScheduledDate: date})
	require.NoError(t, err)
	_, err = f.repos.MaintEntry.Create(ctx, src.ID, drill.ID, repo.MaintenanceEntryCreate{Name: "Completed check", CompletedDate: date, Cost: 10})
	require.NoError(t, err)
	before, err := f.repos.Value.Report(ctx, src.ID)
	require.NoError(t, err)
	candidates, err := f.repos.Garage.CandidateIDs(ctx, src.ID)
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{car.ID}, candidates)
	assert.Zero(t, repo.Totals(before.Items).Vehicles)

	coverage, err := f.repos.Entities.Coverage(ctx, src.ID)
	require.NoError(t, err)
	require.Len(t, coverage.Items, 6)
	maintenance, err := f.repos.MaintEntry.GetMaintenanceByItemID(ctx, src.ID, drill.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, maintenance, 2)

	setEnabled := func(enabled bool) repo.Group {
		g, err := f.repos.Groups.GroupUpdate(ctx, src.ID, repo.GroupUpdate{Name: src.Name, Currency: "EUR",
			Garage: &repo.GarageSettingsUpdate{Enabled: &enabled, TimeZone: new("Europe/Paris"), RemindersPaused: new(false)}})
		require.NoError(t, err)
		return g
	}
	cmd := repo.GarageCommand{Caller: "user:" + owner.ID.String(), Name: "correct-item", Key: "fixture-1", Digest: "fixture-payload-A"}
	writes := 0
	record := func(tx *ent.Tx) (string, error) {
		writes++
		correction, err := repo.NewCorrection(ctx, tx, src.ID, car.ID, owner.ID, "Owner", "Corrected source", "old", "new", now)
		if err != nil {
			return "", err
		}
		return correction.ID.String(), nil
	}
	_, _, err = f.svc.Garage.Command(ctx, src.ID, now, cmd, record)
	require.ErrorIs(t, err, repo.ErrGarageDisabled)
	setEnabled(true)
	stopped := New(f.repos, WithGarageConfig(config.GarageConf{EmergencyStop: true}))
	_, _, err = stopped.Garage.Command(ctx, src.ID, now, cmd, record)
	require.ErrorIs(t, err, repo.ErrGarageEmergencyStop)
	allowed, err := stopped.Garage.RemindersAllowed(ctx, src.ID)
	require.NoError(t, err)
	assert.False(t, allowed)
	original, replayed, err := f.svc.Garage.Command(ctx, src.ID, now, cmd, record)
	require.NoError(t, err)
	assert.False(t, replayed)
	retry, replayed, err := f.svc.Garage.Command(ctx, src.ID, now.Add(time.Hour), cmd, record)
	require.NoError(t, err)
	assert.True(t, replayed)
	assert.Equal(t, original, retry)
	reused := cmd
	reused.Digest = "fixture-payload-B"
	_, _, err = f.svc.Garage.Command(ctx, src.ID, now, reused, record)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)
	assert.Equal(t, 1, writes)

	setEnabled(false)
	after, err := f.repos.Value.Report(ctx, src.ID)
	require.NoError(t, err)
	assert.Equal(t, before.Items, after.Items)
	afterCoverage, err := f.repos.Entities.Coverage(ctx, src.ID)
	require.NoError(t, err)
	assert.Equal(t, coverage, afterCoverage)
	afterMaintenance, err := f.repos.MaintEntry.GetMaintenanceByItemID(ctx, src.ID, drill.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, afterMaintenance, len(maintenance))
	for i := range maintenance {
		assert.Equal(t, maintenance[i].MaintenanceEntry, afterMaintenance[i].MaintenanceEntry)
		assert.Equal(t, "Europe/Paris", afterMaintenance[i].TimeZone)
	}
	setEnabled(true)

	srcContext := Context{Context: ctx, GID: src.ID, UID: owner.ID}
	vehicle, err := f.svc.Garage.SaveVehicle(srcContext, car.ID, repo.VehicleUpdate{
		Kind: "automobile", VIN: fixtureVIN, RequestKey: "archive-profile",
	}, now)
	require.NoError(t, err)
	originalProfile, err := f.client.Entity.Query().Where(entity.ID(car.ID)).QueryVehicleProfile().Only(ctx)
	require.NoError(t, err)
	_, err = f.client.Entity.UpdateOneID(car.ID).SetSoldDate(now).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)

	// Exercise an unknown definition version without a schema change.
	unknown := items["Generator"]
	defs := f.svc.Garage.VehicleDefinitions()
	fixtureKind := garage.VehicleKind{Key: "fixture-tricycle", Name: "Tricycle", Version: 1, Defaults: defs.Kinds[2].Defaults}
	fixtureKind.Defaults.WheelLayout = "two_rear"
	defs.Kinds = append(defs.Kinds, fixtureKind)
	fixtureUpdate := repo.VehicleUpdate{Kind: fixtureKind.Key, Capabilities: &fixtureKind.Defaults, RequestKey: "other-kind"}
	require.NoError(t, normalizeVehicle(&fixtureUpdate, defs))
	_, _, err = f.svc.Garage.Command(ctx, src.ID, now, repo.GarageCommand{
		Caller: cmd.Caller, Name: "fixture-kind", Key: "other-kind", Digest: "fixture-kind-v1",
	}, func(tx *ent.Tx) (string, error) {
		return f.repos.Garage.SaveVehicle(ctx, tx, src.ID, unknown.ID, fixtureUpdate, defs, now)
	})
	require.NoError(t, err)

	file, err := f.repos.Attachments.Create(ctx, car.ID, repo.ItemCreateAttachment{
		Title: "before", Content: strings.NewReader("before"),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	exp, err := f.repos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	var artifact string
	errorsCh := make(chan error, 3)
	go func() {
		var err error
		artifact, _, err = f.svc.Exports.buildArtifact(ctx, exp.ID, src.ID)
		errorsCh <- err
	}()
	go func() {
		_, err := f.repos.Attachments.Replace(ctx, src.ID, car.ID, file.ID, repo.ItemCreateAttachment{
			Title: "after", Content: strings.NewReader("after"),
		}, attachment.TypeManual, false)
		errorsCh <- err
	}()
	go func() {
		_, err := f.repos.MaintEntry.Create(ctx, src.ID, car.ID, repo.MaintenanceEntryCreate{Name: "Concurrent service", CompletedDate: date, Cost: 30})
		errorsCh <- err
	}()
	for range 3 {
		require.NoError(t, <-errorsCh)
	}
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)

	run := func(gid uuid.UUID, payload []byte, currency string) repo.ExportOut {
		t.Helper()
		key := gid.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(key), payload, nil))
		job, err := f.repos.Exports.CreateImport(ctx, gid, key, int64(len(payload)), currency)
		require.NoError(t, err)
		f.svc.Exports.RunImport(ctx, gid, owner.ID, job.ID)
		out, err := f.repos.Exports.Get(ctx, gid, job.ID)
		require.NoError(t, err)
		return out
	}
	bad := run(dst.ID, raw, "")
	assert.Equal(t, "failed", bad.Status)
	assert.Contains(t, bad.Error, "archive currency EUR differs from destination currency USD")
	g, err := f.repos.Groups.GroupByID(ctx, dst.ID)
	require.NoError(t, err)
	assert.Equal(t, "USD", g.Currency)

	unsupported := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name == manifestFile {
			var mf Manifest
			require.NoError(t, json.Unmarshal(data, &mf))
			mf.SchemaVersion++
			var err error
			data, err = json.Marshal(mf)
			require.NoError(t, err)
		}
		return data
	})
	assert.Contains(t, run(dst.ID, unsupported, "EUR").Error, "unsupported archive version")
	invalidProfile := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name != "vehicle_profiles.json" {
			return data
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(data, &rows))
		require.Len(t, rows, 2)
		rows[0]["entity_id"] = uuid.NewString()
		rewritten, err := json.Marshal(rows)
		require.NoError(t, err)
		return rewritten
	})
	assert.Contains(t, run(dst.ID, invalidProfile, "EUR").Error, "not part of this export")
	invalidQuantity := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name != entitiesTable+".json" {
			return data
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(data, &rows))
		for _, row := range rows {
			if row["name"] == unknown.Name {
				row["quantity"] = 2
			}
		}
		rewritten, err := json.Marshal(rows)
		require.NoError(t, err)
		return rewritten
	})
	assert.Contains(t, run(dst.ID, invalidQuantity, "EUR").Error, "single-unit item")

	invalidParent := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name == "garage_corrections.json" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			require.Len(t, rows, 1)
			rows[0]["entity_id"] = uuid.NewString()
			var err error
			data, err = json.Marshal(rows)
			require.NoError(t, err)
		}
		return data
	})
	assert.Contains(t, run(dst.ID, invalidParent, "EUR").Error, "not part of this export")
	duplicate := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		switch name {
		case manifestFile:
			var mf Manifest
			require.NoError(t, json.Unmarshal(data, &mf))
			mf.Counts["attachments"]++
			out, err := json.Marshal(mf)
			require.NoError(t, err)
			return out
		case "attachments.json":
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			require.NotEmpty(t, rows)
			out, err := json.Marshal(append(rows, rows[0]))
			require.NoError(t, err)
			return out
		default:
			return data
		}
	})
	assert.Contains(t, run(dst.ID, duplicate, "EUR").Error, "duplicate attachments archive ID")

	missingEvidence := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if strings.HasPrefix(name, attachmentsDir) {
			return nil
		}
		return data
	})
	assert.Contains(t, run(dst.ID, missingEvidence, "EUR").Error, "archive is missing evidence")
	g, err = f.repos.Groups.GroupByID(ctx, dst.ID)
	require.NoError(t, err)
	assert.Equal(t, "USD", g.Currency)
	ready, err := f.svc.Exports.IsGroupReadyForImport(ctx, dst.ID)
	require.NoError(t, err)
	assert.True(t, ready)

	withHistory, err := f.repos.Groups.GroupCreate(ctx, "Foreign valuation history", owner.ID)
	require.NoError(t, err)
	require.NoError(t, f.repos.Value.ImportSnapshot(ctx, withHistory.ID,
		repo.ValueSnapshot{Date: "2026-12-25", Total: 42, ItemCount: 1}))
	rejected := run(withHistory.ID, raw, "EUR")
	assert.Equal(t, "failed", rejected.Status)
	assert.Contains(t, rejected.Error, "destination has valuation history in USD")
	historyGroup, err := f.repos.Groups.GroupByID(ctx, withHistory.ID)
	require.NoError(t, err)
	assert.Equal(t, "USD", historyGroup.Currency)
	report, err := f.repos.Value.Report(ctx, withHistory.ID)
	require.NoError(t, err)
	require.Len(t, report.History, 1)
	assert.InDelta(t, 42, report.History[0].Total, 0.0001)
	assert.Empty(t, report.Items)

	restored := run(dst.ID, raw, "EUR")
	require.Equal(t, "completed", restored.Status, restored.Error)
	g, err = f.repos.Groups.GroupByID(ctx, dst.ID)
	require.NoError(t, err)
	assert.Equal(t, "EUR", g.Currency)
	assert.Equal(t, repo.GarageSettings{Enabled: true, TimeZone: "Europe/Paris", RemindersPaused: true}, g.Garage)
	restoredCar, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dst.ID)), entity.Name(car.Name)).
		WithAttachments().WithVehicleProfile().Only(ctx)
	require.NoError(t, err)
	assert.NotEqual(t, car.ID, restoredCar.ID)
	require.NotNil(t, restoredCar.Edges.VehicleProfile)
	assert.NotEqual(t, originalProfile.ID, restoredCar.Edges.VehicleProfile.ID)
	dstContext := Context{Context: ctx, GID: dst.ID, UID: owner.ID}
	restoredVehicle, err := f.svc.Garage.Vehicle(dstContext, restoredCar.ID, true, true)
	require.NoError(t, err)
	assert.Equal(t, garage.Former, restoredVehicle.Lifecycle)
	assert.Equal(t, fixtureVIN, restoredVehicle.Profile.Identifiers.VIN)
	assert.Equal(t, vehicle.Profile.Capabilities, restoredVehicle.Profile.Capabilities)
	more, err := f.svc.Garage.Vehicles(dstContext, repo.VehicleQuery{Kind: fixtureKind.Key}, false, false)
	require.NoError(t, err)
	require.Len(t, more.Vehicles, 1)
	future, err := f.svc.Garage.Vehicle(dstContext, more.Vehicles[0].EntityID, false, true)
	require.NoError(t, err)
	assert.False(t, future.Profile.Editable)
	assert.Equal(t, "two_rear", future.Profile.Capabilities.WheelLayout)
	require.Len(t, restoredCar.Edges.Attachments, 1)
	restoredFile := restoredCar.Edges.Attachments[0]
	data, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(restoredFile.Path))
	require.NoError(t, err)
	assert.Equal(t, restoredFile.Title, string(data))
	assert.Contains(t, []string{"before", "after"}, restoredFile.Title)
	correction, err := f.client.GarageCorrection.Query().Where(garagecorrection.EntityID(restoredCar.ID)).Only(ctx)
	require.NoError(t, err)
	assert.NotEqual(t, original, correction.ID.String())
	assert.Nil(t, correction.ActorID)
	assert.True(t, correction.Historical)
	assert.Equal(t, "Owner", correction.ActorLabel)
	assert.True(t, now.Equal(correction.CreatedAt))
	assert.Equal(t, "Corrected source", correction.Reason)
	assert.Equal(t, "old", correction.OldValue)
	assert.Equal(t, "new", correction.NewValue)
	copies, err := f.client.GarageCommandReceipt.Query().Where(garagecommandreceipt.GroupID(dst.ID)).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, copies)
	require.NoError(t, f.repos.Garage.PurgeReceipts(ctx, now.Add(30*24*time.Hour)))
	copies, err = f.client.GarageCommandReceipt.Query().Where(garagecommandreceipt.GroupID(src.ID)).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, copies)

	checkLegacyGarageRestores(t, f, ctx, owner.ID, drill.Name, date, raw, run)
}

func checkLegacyGarageRestores(t *testing.T, f garageFixture, ctx context.Context, ownerID uuid.UUID, drillName string, date types.Date,
	raw []byte, run func(uuid.UUID, []byte, string) repo.ExportOut) {
	t.Helper()

	legacyUsage, err := f.repos.Groups.GroupCreate(ctx, "Restore v4", ownerID)
	require.NoError(t, err)
	v4Job := run(legacyUsage.ID, garageArchiveForVersion(t, raw, 4), "EUR")
	require.Equal(t, "completed", v4Job.Status, v4Job.Error)

	m1, err := f.repos.Groups.GroupCreate(ctx, "Restore v3", ownerID)
	require.NoError(t, err)
	v3 := garageArchiveForVersion(t, raw, 3)
	m1Job := run(m1.ID, v3, "EUR")
	require.Equal(t, "completed", m1Job.Status, m1Job.Error)
	m1Context := Context{Context: ctx, GID: m1.ID, UID: ownerID}
	m1Page, err := f.svc.Garage.Vehicles(m1Context, repo.VehicleQuery{}, false, false)
	require.NoError(t, err)
	require.Len(t, m1Page.Vehicles, 2)

	m0, err := f.repos.Groups.GroupCreate(ctx, "Restore v2", ownerID)
	require.NoError(t, err)
	v2 := garageArchiveForVersion(t, raw, 2)
	m0Job := run(m0.ID, v2, "EUR")
	require.Equal(t, "completed", m0Job.Status, m0Job.Error)
	m0Context := Context{Context: ctx, GID: m0.ID, UID: ownerID}
	m0Page, err := f.svc.Garage.Vehicles(m0Context, repo.VehicleQuery{}, false, false)
	require.NoError(t, err)
	assert.Empty(t, m0Page.Vehicles)

	legacy, err := f.repos.Groups.GroupCreate(ctx, "Legacy restore", ownerID)
	require.NoError(t, err)
	v1 := rewriteGarageArchive(t, garageArchiveForVersion(t, raw, 1), func(name string, data []byte) []byte {
		if name == "maintenance_entries.json" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			for _, row := range rows {
				if row["name"] == "Scheduled check" {
					row["date"] = "0000-12-31T18:09:24-05:50"
					row["scheduled_date"] = "2026-12-24T18:00:00-06:00"
				}
				if row["name"] == "Completed check" {
					row["date"] = "2026-12-24T18:00:00-06:00"
					row["scheduled_date"] = "0000-12-31T18:09:24-05:50"
				}
			}
			var err error
			data, err = json.Marshal(rows)
			require.NoError(t, err)
		}
		return data
	})
	failed := run(legacy.ID, v1, "")
	assert.Contains(t, failed.Error, "confirm destination currency USD")
	success := run(legacy.ID, v1, "USD")
	require.Equal(t, "completed", success.Status, success.Error)
	g, err := f.repos.Groups.GroupByID(ctx, legacy.ID)
	require.NoError(t, err)
	assert.Equal(t, repo.GarageSettings{TimeZone: "UTC", RemindersPaused: true}, g.Garage)
	legacyDrill, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(legacy.ID)), entity.Name(drillName)).Only(ctx)
	require.NoError(t, err)
	legacyVisits, err := f.repos.MaintEntry.GetMaintenanceByItemID(ctx, legacy.ID, legacyDrill.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, legacyVisits, 2)
	for _, visit := range legacyVisits {
		switch visit.Name {
		case "Scheduled check":
			assert.True(t, visit.CompletedDate.Time().IsZero())
			assert.Equal(t, date, visit.ScheduledDate)
		case "Completed check":
			assert.True(t, visit.ScheduledDate.Time().IsZero())
			assert.Equal(t, date, visit.CompletedDate)
		default:
			t.Fatalf("unexpected legacy maintenance entry %q", visit.Name)
		}
	}
}

func garageArchiveForVersion(t *testing.T, raw []byte, version int) []byte {
	t.Helper()
	return rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		for _, spec := range exportTables {
			if spec.firstVersion > version && name == spec.name+".json" {
				return nil
			}
		}
		if version < attachmentOrganizationArchiveVersion && name == "attachments.json" {
			return legacyAttachmentTable(t, data)
		}
		if version < itemHistoryArchiveVersion && name == entitiesTable+".json" {
			// Archives before version 25 have no AI description or native barcode.
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			for _, row := range rows {
				delete(row, "ai_description")
				delete(row, "product_barcode")
			}
			out, err := json.Marshal(rows)
			require.NoError(t, err)
			return out
		}
		if version < wheelWarningsArchiveVersion && name == partsActions+".json" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(data, &rows))
			for _, row := range rows {
				delete(row, "wheel_warnings")
			}
			out, err := json.Marshal(rows)
			require.NoError(t, err)
			return out
		}
		if name != manifestFile {
			return data
		}
		var mf Manifest
		require.NoError(t, json.Unmarshal(data, &mf))
		mf.SchemaVersion = version
		if version < labelContactArchiveVersion {
			mf.Contact = nil
		}
		if version == 1 {
			mf.Garage, mf.SourceCurrency = nil, ""
		}
		for _, spec := range exportTables {
			if spec.firstVersion > version {
				delete(mf.Counts, spec.name)
			}
		}
		out, err := json.Marshal(mf)
		require.NoError(t, err)
		return out
	})
}

func rewriteGarageArchive(t *testing.T, raw []byte, rewrite func(string, []byte) []byte) []byte {
	t.Helper()
	input, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	for _, original := range input.File {
		r, err := original.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		data = rewrite(original.Name, data)
		if data == nil {
			continue
		}
		w, err := out.Create(original.Name)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, out.Close())
	return buf.Bytes()
}

// Restrictive FKs model the exact contracts that priced records and document
// links will use without introducing those records into M0.
func TestGarageFutureReferenceContracts(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { checkGarageCurrencyReference(t, dialect) })
	}
}

func checkGarageCurrencyReference(t *testing.T, dialect string) {
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx := context.Background()
	g, err := f.repos.Groups.GroupCreate(ctx, "Fixture", uuid.Nil)
	require.NoError(t, err)
	q := "CREATE TABLE fixture_price (group_id uuid NOT NULL, currency text NOT NULL, FOREIGN KEY(group_id, currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT)"
	_, err = f.client.Sql().ExecContext(ctx, q)
	require.NoError(t, err)
	_, err = f.client.Sql().ExecContext(ctx, rebindPlaceholders("INSERT INTO fixture_price VALUES (?, 'usd')", dialect), g.ID.String())
	require.NoError(t, err)
	baseline, err := f.repos.Groups.GroupByID(ctx, g.ID)
	require.NoError(t, err)

	_, err = f.repos.Groups.GroupUpdate(ctx, g.ID, repo.GroupUpdate{Name: "Attempt", Currency: "EUR"})
	require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
	actual, err := f.repos.Groups.GroupByID(ctx, g.ID)
	require.NoError(t, err)
	assert.Equal(t, baseline.Name, actual.Name)
	assert.Equal(t, baseline.Currency, actual.Currency)
	assert.True(t, baseline.UpdatedAt.Equal(actual.UpdatedAt), "expected unchanged updated_at %s, got %s",
		baseline.UpdatedAt.Format(time.RFC3339Nano), actual.UpdatedAt.Format(time.RFC3339Nano))
}

func TestGarageAttachmentRollbackAndCleanup(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { checkGarageAttachmentRollback(t, dialect) })
	}
}

func checkGarageAttachmentRollback(t *testing.T, dialect string) {
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx := context.Background()
	g, err := f.repos.Groups.GroupCreate(ctx, "Files", uuid.Nil)
	require.NoError(t, err)
	other, err := f.repos.Groups.GroupCreate(ctx, "Unrelated", uuid.Nil)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Tool", Quantity: 1})
	require.NoError(t, err)
	neighbor, err := f.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Unrelated tool", Quantity: 1})
	require.NoError(t, err)
	upload := func(itemID uuid.UUID, title, content string) *ent.Attachment {
		t.Helper()
		a, err := f.repos.Attachments.Create(ctx, itemID, repo.ItemCreateAttachment{Title: title, Content: strings.NewReader(content)}, attachment.TypeManual, false)
		require.NoError(t, err)
		return a
	}
	original := upload(item.ID, "shared", "shared bytes")
	unlinked := upload(item.ID, "unlinked", "unlinked bytes")
	unrelated := upload(neighbor.ID, "shared", "shared bytes")
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	thumbPath, _ := f.repos.Attachments.ComputeContentPath(g.ID, []byte("thumbnail"))
	require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(thumbPath), []byte("thumbnail"), nil))
	thumb, err := f.client.Attachment.Create().SetType(attachment.TypeThumbnail).SetPath(thumbPath).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	require.NoError(t, f.client.Attachment.UpdateOneID(original.ID).SetThumbnailID(thumb.ID).Exec(repo.FixtureCtx(ctx)))
	_, err = f.client.Sql().ExecContext(ctx, "CREATE TABLE fixture_link (attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE RESTRICT)")
	require.NoError(t, err)
	_, err = f.client.Sql().ExecContext(ctx, rebindPlaceholders("INSERT INTO fixture_link VALUES (?)", dialect), thumb.ID.String())
	require.NoError(t, err)

	assertPresent := func(a *ent.Attachment) {
		t.Helper()
		_, err := f.client.Attachment.Get(ctx, a.ID)
		require.NoError(t, err)
		exists, err := bucket.Exists(ctx, f.repos.Attachments.GetFullPath(a.Path))
		require.NoError(t, err)
		assert.True(t, exists)
	}
	require.ErrorIs(t, f.repos.Attachments.Delete(ctx, g.ID, original.ID), repo.ErrAttachmentReferenced)
	_, err = f.repos.Attachments.Replace(ctx, g.ID, item.ID, original.ID, repo.ItemCreateAttachment{Title: "bad", Content: strings.NewReader("bad")}, attachment.TypeManual, false)
	require.ErrorIs(t, err, repo.ErrAttachmentReferenced)
	require.ErrorIs(t, f.repos.Attachments.CheckItemAttachmentsRemovable(ctx, g.ID, item.ID), repo.ErrAttachmentReferenced)
	require.ErrorIs(t, f.repos.Entities.DeleteByGroup(ctx, g.ID, item.ID), repo.ErrAttachmentReferenced)
	_, err = f.repos.Entities.WipeInventory(ctx, g.ID, true, true, true)
	require.ErrorIs(t, err, repo.ErrAttachmentReferenced)
	_, err = f.repos.Groups.GroupDelete(ctx, g.ID)
	require.ErrorIs(t, err, repo.ErrAttachmentReferenced)
	for _, a := range []*ent.Attachment{original, thumb, unlinked, unrelated} {
		assertPresent(a)
	}
	queued, err := f.client.AttachmentCleanupJob.Query().Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, queued)

	_, err = f.client.Sql().ExecContext(ctx, "DROP TABLE fixture_link")
	require.NoError(t, err)
	invalidStorage := repo.New(f.client, nil, config.Storage{ConnString: "invalid-test-scheme://"}, "", config.Thumbnail{}, nil)
	_, err = invalidStorage.Attachments.Replace(ctx, g.ID, item.ID, original.ID, repo.ItemCreateAttachment{
		Title: "blob-failure", Content: strings.NewReader("never uploaded"),
	}, attachment.TypeManual, false)
	require.Error(t, err)
	assertPresent(original)
	assertPresent(thumb)

	const sqliteFailure = `CREATE TRIGGER reject_attachment_insert BEFORE INSERT ON attachments
		WHEN NEW.title = 'database-failure' BEGIN SELECT RAISE(ABORT, 'injected insertion failure'); END`
	const postgresFailure = `ALTER TABLE attachments ADD CONSTRAINT reject_attachment_insert CHECK (title <> 'database-failure')`
	failure := sqliteFailure
	if dialect == config.DriverPostgres {
		failure = postgresFailure
	}
	_, err = f.client.Sql().ExecContext(ctx, failure)
	require.NoError(t, err)
	_, err = f.repos.Attachments.Replace(ctx, g.ID, item.ID, original.ID, repo.ItemCreateAttachment{
		Title: "database-failure", Content: strings.NewReader("staged before database rejected it"),
	}, attachment.TypeManual, false)
	require.Error(t, err)
	assertPresent(original)
	assertPresent(thumb)
	failedKey, _ := f.repos.Attachments.ComputeContentPath(g.ID, []byte("staged before database rejected it"))
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, time.Now()))
	failedBlobExists, err := bucket.Exists(ctx, f.repos.Attachments.GetFullPath(failedKey))
	require.NoError(t, err)
	assert.False(t, failedBlobExists)

	require.NoError(t, f.repos.Attachments.Delete(ctx, g.ID, original.ID))
	reused := upload(item.ID, "new copy", "shared bytes")
	assert.Equal(t, original.Path, reused.Path)
	now := time.Now().Add(time.Second)
	require.Error(t, invalidStorage.Attachments.CleanupFiles(ctx, now))
	assertPresent(reused)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(2*time.Minute)))
	assertPresent(reused)
	hasThumb, err := bucket.Exists(ctx, f.repos.Attachments.GetFullPath(thumb.Path))
	require.NoError(t, err)
	assert.False(t, hasThumb)

	_, err = f.repos.Groups.GroupDelete(ctx, g.ID)
	require.NoError(t, err)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(3*time.Minute)))
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(4*time.Minute)))
	for _, a := range []*ent.Attachment{reused, unlinked} {
		hasBlob, err := bucket.Exists(ctx, f.repos.Attachments.GetFullPath(a.Path))
		require.NoError(t, err)
		assert.False(t, hasBlob)
	}
	assertPresent(unrelated)
}

func TestGarageInventoryGuardsLeaveRowsUnchanged(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx := context.Background()
	g, err := f.repos.Groups.GroupCreate(ctx, "Garage inventory", uuid.Nil)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(ctx, g.ID, repo.GroupUpdate{Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: new(true)}})
	require.NoError(t, err)
	itemType, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	locationType, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, true)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Tracked fixture", Quantity: 1, ImportRef: "tracked"})
	require.NoError(t, err)
	ordinary, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Ordinary", Quantity: 1})
	require.NoError(t, err)
	_, err = f.client.Entity.UpdateOneID(item.ID).SetSerialNumber("secret serial").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	now := time.Now()
	_, _, err = f.svc.Garage.Command(ctx, g.ID, now, repo.GarageCommand{Caller: "fixture", Name: "correction", Key: "1", Digest: "1"}, func(tx *ent.Tx) (string, error) {
		h, err := repo.NewCorrection(ctx, tx, g.ID, item.ID, uuid.Nil, "Fixture", "Correction", "x", "y", now)
		if err != nil {
			return "", err
		}
		return h.ID.String(), nil
	})
	require.NoError(t, err)

	for _, pair := range [][2]uuid.UUID{{item.ID, ordinary.ID}, {ordinary.ID, item.ID}} {
		_, err = f.repos.Entities.Merge(ctx, g.ID, repo.EntityMerge{SourceID: pair[0], TargetID: pair[1], DryRun: true})
		require.ErrorIs(t, err, repo.ErrGarageMerge)
	}
	require.ErrorIs(t, f.repos.Entities.Patch(ctx, g.ID, item.ID, repo.EntityPatch{Quantity: new(2.0)}), repo.ErrGarageIdentity)
	require.ErrorIs(t, f.repos.Entities.Patch(ctx, g.ID, item.ID, repo.EntityPatch{EntityTypeID: locationType.ID}), repo.ErrGarageIdentity)
	_, err = f.repos.Entities.UpdateByGroup(ctx, g.ID, repo.EntityUpdate{ID: item.ID, Name: "bad change", Quantity: 1, EntityTypeID: locationType.ID})
	require.ErrorIs(t, err, repo.ErrGarageIdentity)
	_, err = f.repos.EntityTypes.Update(ctx, g.ID, repo.EntityTypeUpdate{ID: itemType.ID, Name: "bad type", IsLocation: true})
	require.ErrorIs(t, err, repo.ErrGarageIdentity)

	csv := "HB.import_ref,HB.name,HB.quantity,HB.tags,HB.serial_number\nnew,New row,1,Made during import,\ntracked,Tracked fixture,1,,different serial\n"
	_, err = f.svc.Entities.CsvImport(ctx, g.ID, strings.NewReader(csv))
	require.ErrorIs(t, err, repo.ErrGarageReview)
	exists, err := f.repos.Entities.CheckRef(ctx, g.ID, "new")
	require.NoError(t, err)
	assert.False(t, exists)
	got, err := f.repos.Entities.GetOneByGroup(ctx, g.ID, item.ID)
	require.NoError(t, err)
	assert.Equal(t, item.Name, got.Name)
	assert.Equal(t, itemType.ID, got.EntityType.ID)
	assert.Equal(t, "secret serial", got.SerialNumber)

	copied, err := f.repos.Entities.Duplicate(ctx, g.ID, item.ID, repo.DuplicateOptions{CopyMaintenance: true})
	require.NoError(t, err)
	assert.Empty(t, copied.SerialNumber)
	copiedPreview, err := f.repos.Entities.DeletionPreview(ctx, g.ID, copied.ID)
	require.NoError(t, err)
	assert.Zero(t, copiedPreview.GarageCorrections)
	preview, err := f.repos.Entities.DeletionPreview(ctx, g.ID, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, preview.GarageCorrections)
	require.ErrorIs(t, f.repos.Entities.DeleteByGroup(ctx, g.ID, item.ID), repo.ErrGarageDelete)
	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(ctx, g.ID, item.ID, true))
	exists, err = f.client.GarageCorrection.Query().Where(garagecorrection.EntityID(item.ID)).Exist(ctx)
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestGarageArchiveTimestampsUseUTC(t *testing.T) {
	chicago, err := time.LoadLocation("America/Chicago")
	require.NoError(t, err)
	zero := time.Time{}.In(chicago)
	data, err := json.Marshal(normalizeScan(zero))
	require.NoError(t, err)
	assert.JSONEq(t, `"0001-01-01T00:00:00Z"`, string(data))

	data, err = json.Marshal(normalizeScan(time.Date(2024, 4, 3, 0, 0, 0, 0, time.UTC).In(chicago)))
	require.NoError(t, err)
	assert.JSONEq(t, `"2024-04-03T00:00:00Z"`, string(data))
}

func TestGarageMergeObservesConcurrentCorrection(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			g, err := f.repos.Groups.GroupCreate(ctx, "Merge guard", uuid.Nil)
			require.NoError(t, err)
			enabled := true
			_, err = f.repos.Groups.GroupUpdate(ctx, g.ID, repo.GroupUpdate{
				Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: &enabled},
			})
			require.NoError(t, err)
			source, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Source", Quantity: 1})
			require.NoError(t, err)
			target, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Target", Quantity: 1})
			require.NoError(t, err)

			inserted, release := make(chan struct{}), make(chan struct{})
			commandDone, mergeDone := make(chan error, 1), make(chan error, 1)
			now := time.Now()
			go func() {
				_, _, err := f.svc.Garage.Command(ctx, g.ID, now,
					repo.GarageCommand{Caller: "fixture", Name: "correction", Key: "merge-race", Digest: "1"},
					func(tx *ent.Tx) (string, error) {
						c, err := repo.NewCorrection(ctx, tx, g.ID, source.ID, uuid.Nil, "Fixture", "Correction", "x", "y", now)
						if err != nil {
							return "", err
						}
						close(inserted)
						select {
						case <-release:
							return c.ID.String(), nil
						case <-ctx.Done():
							return "", ctx.Err()
						}
					})
				commandDone <- err
			}()
			select {
			case <-inserted:
			case err := <-commandDone:
				t.Fatalf("Garage command ended before beginning the merge: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			waited := f.client.Sql().Stats().WaitCount
			go func() {
				_, err := f.repos.Entities.Merge(ctx, g.ID, repo.EntityMerge{
					SourceID: source.ID, TargetID: target.ID, SourceDisposition: "archive",
				})
				mergeDone <- err
			}()

			ready := func() bool {
				if dialect == config.DriverSqlite3 {
					return f.client.Sql().Stats().WaitCount > waited
				}
				var blocked bool
				const query = `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
					AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`
				err := f.client.Sql().QueryRowContext(ctx, query).Scan(&blocked)
				return err == nil && blocked
			}
			// Record that the merge waited for the write already in progress
			// before releasing it to make the newly tracked item visible.
			assert.Eventually(t, ready, 3*time.Second, 10*time.Millisecond)
			close(release)
			require.NoError(t, <-commandDone)
			require.ErrorIs(t, <-mergeDone, repo.ErrGarageMerge)
			got, err := f.repos.Entities.GetOneByGroup(ctx, g.ID, source.ID)
			require.NoError(t, err)
			assert.False(t, got.Archived)
		})
	}
}

func legacyAttachmentTable(t *testing.T, data []byte) []byte {
	t.Helper()
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(data, &rows))
	for _, row := range rows {
		for _, column := range attachmentOrganizationColumns {
			delete(row, column)
		}
	}
	out, err := json.Marshal(rows)
	require.NoError(t, err)
	return out
}
