package services

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageOwnershipMountedWarrantyDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			verifyMountedWarranty(t, f)
		})
	}
}

func TestGarageOwnershipCollectionRemovalWithAdoptedWheelWarranty(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			other, _, otherWheel, otherTerm := adoptWheelWarrantyFixture(t, f)

			for _, tc := range []struct {
				name          string
				deleteGroup   bool
				keepLocations bool
			}{
				{name: "wipe and retain locations", keepLocations: true},
				{name: "wipe including locations"},
				{name: "delete collection", deleteGroup: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					sc, itemID, wheelID, termID := adoptWheelWarrantyFixture(t, f)
					locationType, err := f.repos.EntityTypes.GetDefault(sc, sc.GID, true)
					require.NoError(t, err)
					location, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{
						Name: "Workshop", Quantity: 1, EntityTypeID: locationType.ID,
					})
					require.NoError(t, err)
					require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, itemID, true), repo.ErrPartsHistory)
					linked, err := f.client.GarageCoverageTerm.Get(sc, termID)
					require.NoError(t, err)
					require.Equal(t, &wheelID, linked.WheelSourceID)

					if tc.deleteGroup {
						_, err = f.repos.Groups.GroupDelete(sc, sc.GID)
					} else {
						_, err = f.repos.Entities.WipeInventory(sc, sc.GID, false, !tc.keepLocations, false)
					}
					require.NoError(t, err)
					_, err = f.client.Entity.Get(sc, itemID)
					require.True(t, ent.IsNotFound(err))
					_, err = f.client.GarageWheelItem.Get(sc, wheelID)
					require.True(t, ent.IsNotFound(err))
					_, err = f.client.GarageCoverageTerm.Get(sc, termID)
					require.True(t, ent.IsNotFound(err))
					_, err = f.client.Entity.Get(sc, location.ID)
					if tc.keepLocations {
						require.NoError(t, err)
					} else {
						require.True(t, ent.IsNotFound(err))
					}
					_, err = f.client.Group.Get(sc, sc.GID)
					if tc.deleteGroup {
						require.True(t, ent.IsNotFound(err))
					} else {
						require.NoError(t, err)
					}

					untouched, err := f.client.GarageCoverageTerm.Get(other, otherTerm)
					require.NoError(t, err)
					require.Equal(t, &otherWheel, untouched.WheelSourceID)
				})
			}
		})
	}
}

func adoptWheelWarrantyFixture(t *testing.T, f garageFixture) (Context, uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	sc, item := usageFixture(t, f)
	// Seed the original terms as they could have been stored before M8.
	wheel, err := f.client.GarageWheelItem.Create().SetItemID(item.ID).SetKind(garage.TireKind).
		SetWarrantyNotes("Earlier tire terms").Save(sc)
	require.NoError(t, err)
	adopted, err := f.svc.Garage.AdoptGarageWheelWarranty(sc, item.ID, repo.GarageWheelWarrantyAdoption{
		ServiceCommand:       repo.ServiceCommand{ExpectedRevision: wheel.Revision, RequestKey: uuid.NewString()},
		SourceID:             wheel.ID,
		GarageCoverageFields: repo.GarageCoverageFields{Kind: "tire", Name: "Earlier tire warranty", Notes: wheel.WarrantyNotes},
	}, usageTestNow)
	require.NoError(t, err)
	return sc, item.ID, wheel.ID, adopted.ID
}

func verifyMountedWarranty(t *testing.T, f garageFixture) {
	t.Helper()
	sc, car := usageFixture(t, f)
	registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
	set, tire := seasonalWheelUsage(t, f, sc, car)
	g := f.svc.Garage
	now := time.Date(2025, 1, 21, 18, 0, 0, 0, time.UTC)
	snapshot, err := g.GarageOwnership(sc, set.ItemID, now)
	require.NoError(t, err)
	require.NotNil(t, snapshot.WheelWarrantySource)
	source := snapshot.WheelWarrantySource
	require.NotEmpty(t, source.Notes)
	require.Empty(t, source.Distance)
	adoption := repo.GarageWheelWarrantyAdoption{
		ServiceCommand: repo.ServiceCommand{ExpectedRevision: source.Revision, RequestKey: "adopt-wheel-source"},
		SourceID:       source.ID,
		GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "tire", Name: "Earlier wheel warranty", Notes: source.Notes,
		},
	}
	adopted, err := g.AdoptGarageWheelWarranty(sc, set.ItemID, adoption, now)
	require.NoError(t, err)
	replayed, err := g.AdoptGarageWheelWarranty(sc, set.ItemID, adoption, now)
	require.NoError(t, err)
	require.Equal(t, adopted.ID, replayed.ID)
	adoption.RequestKey = "second-adoption"
	_, err = g.AdoptGarageWheelWarranty(sc, set.ItemID, adoption, now)
	require.ErrorIs(t, err, repo.ErrOwnershipConflict)
	_, err = g.SaveWheelItem(sc, set.ItemID, repo.WheelItemInput{WheelSpec: garage.WheelSpec{
		Kind: garage.WheelSetKind, Layout: set.Layout, Positions: set.Positions, WarrantyNotes: "Attempted overwrite",
	}, ServiceCommand: repo.ServiceCommand{ExpectedRevision: set.Revision, RequestKey: "change-original-warranty"}}, now)
	require.ErrorIs(t, err, repo.ErrOwnershipConflict)

	for _, tc := range []struct{ start, limit, known, state string }{
		{"2025-01-01", "3500", "4000", garage.CoverageExpired},
		{"2025-01-20", "1500", "1000", ""},
		{"", "500", "", garage.CoverageUncertain},
	} {
		term, err := g.SaveGarageCoverage(sc, tire.ItemID, uuid.Nil, repo.GarageCoverageUpdate{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()},
			GarageCoverageFields: repo.GarageCoverageFields{Kind: "tire", Name: "Mounted-distance warranty",
				WarrantyTerms: garage.WarrantyTerms{StartsOn: tc.start, UsageLimit: tc.limit, UsageMode: garage.UsageRelative,
					UsageSource: garage.UsageMounted, UsageUnit: "mi"}},
		}, now)
		require.NoError(t, err)
		view, err := g.GarageOwnership(sc, tire.ItemID, now)
		require.NoError(t, err)
		for _, row := range view.Warranties {
			if row.ID != term.ID {
				continue
			}
			require.Equal(t, tc.known, row.Status.KnownUsage)
			if tc.state != "" {
				require.Equal(t, tc.state, row.Status.State)
			}
			if tc.known != "" {
				require.Equal(t, "2025-01-21", row.Status.MeasuredThrough)
			}
		}
	}
	checkWheelVisitMeasurement(t, f, sc, car.ID, tire.ItemID)
	originalMeasurements, err := g.WheelMeasurements(sc, tire.ItemID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, originalMeasurements.Measurements, 1)
	archive := exportReminderFixture(t, f, sc)
	for _, version := range []int{wheelsArchiveVersion, ownershipArchiveVersion} {
		dest := sc
		groupCreated, err := f.repos.Groups.GroupCreate(sc, "Wheel warranty recovery", sc.UID)
		require.NoError(t, err)
		dest.GID = groupCreated.ID
		bytes := archive
		if version < ownershipArchiveVersion {
			bytes = garageArchiveForVersion(t, archive, version)
		}
		restored := importReminderFixture(t, f, dest, bytes)
		require.Equal(t, "completed", restored.Status, restored.Error)
		restoredTire, err := f.client.Entity.Query().Where(entity.Name(tire.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
		require.NoError(t, err)
		measurements, err := g.WheelMeasurements(dest, restoredTire.ID, uuid.Nil, 10)
		require.NoError(t, err)
		require.Len(t, measurements.Measurements, 1)
		require.Equal(t, &restoredTire.ID, measurements.Measurements[0].TireID)
		require.Equal(t, originalMeasurements.Measurements[0].WheelObservation, measurements.Measurements[0].WheelObservation)
		require.NotEqual(t, originalMeasurements.Measurements[0].ID, measurements.Measurements[0].ID)
		setItem, err := f.client.Entity.Query().Where(entity.Name(set.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
		require.NoError(t, err)
		wheel, err := f.client.GarageWheelItem.Query().Where(garagewheelitem.ItemID(setItem.ID)).Only(dest)
		require.NoError(t, err)
		require.Equal(t, source.Notes, wheel.WarrantyNotes)
		require.NotEqual(t, source.ID, wheel.ID)
		view, err := g.GarageOwnership(dest, setItem.ID, now)
		require.NoError(t, err)
		if version == wheelsArchiveVersion {
			require.Empty(t, view.Warranties)
			require.NotNil(t, view.WheelWarrantySource)
			require.Equal(t, wheel.ID, view.WheelWarrantySource.ID)
		} else {
			require.Nil(t, view.WheelWarrantySource)
			require.Len(t, view.Warranties, 1)
			require.Equal(t, &wheel.ID, view.Warranties[0].WheelSourceID)
			require.Equal(t, source.Notes, view.Warranties[0].Notes)
		}
	}
}

func TestGarageOwnershipWheelDeadlineUpgrade(t *testing.T) {
	const wheelMigration = 20261231000012
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var deadline *ent.GarageDeadline
			var delivery *ent.GarageDelivery
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), wheelMigration,
				func(prior garageFixture) {
					var item repo.EntityOut
					sc, item = usageFixture(t, prior)
					_, destination := setupReleaseReminder(t, prior, sc, item.ID)
					old := seedWheelUpgradeDeadlines(t, prior.client, sc, item.ID)
					measurement, err := prior.client.GarageWheelMeasurement.Create().SetGroupID(sc.GID).SetItemID(item.ID).
						SetKind(garage.WheelTread).SetObservedDate("2025-08-01").SetObservedOrder(1).SetRawValue("3").SetRawUnit("mm").Save(sc)
					require.NoError(t, err)
					q := rebindPlaceholders(`INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id, schedule_revision_id,
						wheel_measurement_id, phase, slot, occurrence_key, quiet_through_stage) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, dialect)
					id := uuid.New()
					_, err = prior.client.Sql().ExecContext(sc, q, id, usageTestNow, usageTestNow, item.ID,
						*old[0].ScheduleRevisionID, measurement.ID, "condition", 1, "wheel/history", "approaching")
					require.NoError(t, err)
					deadline = &ent.GarageDeadline{ID: id, WheelMeasurementID: &measurement.ID, OccurrenceKey: "wheel/history",
						ScheduleRevisionID: old[0].ScheduleRevisionID, QuietThroughStage: "approaching"}
					delivery, err = prior.client.GarageDelivery.Create().SetDeadlineID(id).SetDestinationID(destination.DestinationID).
						SetStage(garagedelivery.StageDue).SetState(garagedelivery.StateSending).SetAttempts(3).
						SetClaimToken(uuid.New()).SetNextAt(usageTestNow.Add(time.Minute)).Save(sc)
					require.NoError(t, err)
				})
			checkPreservedWheelDeadline(t, f, sc, dialect, deadline, delivery)
			db := f.client.Sql()
			require.NoError(t, goose.DownTo(db, dialect, wheelMigration))
			checkPreservedWheelDeadline(t, f, sc, dialect, deadline, delivery)
			require.NoError(t, goose.Up(db, dialect))
			checkPreservedWheelDeadline(t, f, sc, dialect, deadline, delivery)

			require.NoError(t, f.client.GarageWheelMeasurement.DeleteOneID(*deadline.WheelMeasurementID).Exec(sc))
			_, err := f.client.GarageDeadline.Get(sc, deadline.ID)
			require.True(t, ent.IsNotFound(err))
			_, err = f.client.GarageDelivery.Get(sc, delivery.ID)
			require.True(t, ent.IsNotFound(err))
		})
	}
}

func checkPreservedWheelDeadline(t *testing.T, f garageFixture, sc Context, dialect string, original *ent.GarageDeadline, delivery *ent.GarageDelivery) {
	t.Helper()
	db := f.client.Sql()
	q := rebindPlaceholders(`SELECT entity_id, schedule_revision_id, wheel_measurement_id, occurrence_key, quiet_through_stage
		FROM garage_deadlines WHERE id = ?`, dialect)
	var entityID, revisionID, measurementID uuid.UUID
	var occurrence, quiet string
	require.NoError(t, db.QueryRowContext(sc, q, original.ID).Scan(&entityID, &revisionID, &measurementID, &occurrence, &quiet))
	require.Equal(t, *original.WheelMeasurementID, measurementID)
	require.Equal(t, *original.ScheduleRevisionID, revisionID)
	require.Equal(t, original.OccurrenceKey, occurrence)
	require.Equal(t, original.QuietThroughStage, quiet)

	wire, err := f.client.GarageDelivery.Get(sc, delivery.ID)
	require.NoError(t, err)
	require.Equal(t, delivery.DeadlineID, wire.DeadlineID)
	require.Equal(t, delivery.DestinationID, wire.DestinationID)
	require.Equal(t, delivery.Stage, wire.Stage)
	require.Equal(t, delivery.State, wire.State)
	require.Equal(t, delivery.ClaimToken, wire.ClaimToken)
	require.Equal(t, delivery.Attempts, wire.Attempts)
	require.True(t, delivery.NextAt.Equal(*wire.NextAt))

	const index = "garagedeadline_wheel_measurement_id"
	var indexed int
	indexQuery := "SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ? AND tbl_name = 'garage_deadlines'"
	if dialect == config.DriverPostgres {
		indexQuery = "SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ? AND tablename = 'garage_deadlines'"
	}
	require.NoError(t, db.QueryRowContext(sc, rebindPlaceholders(indexQuery, dialect), index).Scan(&indexed))
	require.Equal(t, 1, indexed)
	insert := rebindPlaceholders(`INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id, schedule_revision_id,
		wheel_measurement_id, phase, slot, occurrence_key, quiet_through_stage) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, dialect)
	_, err = db.ExecContext(sc, insert, uuid.New(), usageTestNow, usageTestNow, entityID, revisionID, measurementID, "pre_ride", 1, "bad-wheel-phase", "")
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "check constraint")
	_, err = db.ExecContext(sc, insert, uuid.New(), usageTestNow, usageTestNow, entityID, revisionID, uuid.New(), "condition", 1, "missing-wheel-evidence", "")
	require.Error(t, err)
	require.Contains(t, strings.ToLower(err.Error()), "foreign key")
}
