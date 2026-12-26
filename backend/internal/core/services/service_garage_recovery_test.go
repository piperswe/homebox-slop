package services

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const garageM5Version int64 = 20261231000010

// A logical restore uses an independent database and blob store. Reopening the
// destination separately exercises durable data, including the reminder fence.
func TestGarageReleaseRecovery(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			source := newGarageFixture(t, dialect, dsn, preGarageVersion)
			sc, generator := usageFixture(t, source)
			for index := range garageReleaseVehicles {
				item, _ := seedReleaseVehicle(t, source, sc, index)
				if index == 0 {
					addReleaseOwnerPlans(t, source, sc, item.ID)
				}
			}
			checkReleaseGarageList(t, source.svc.Garage, sc)
			data := seedReleaseRecovery(t, source, sc, generator.ID)
			source = source.restart()
			checkReleaseGarageList(t, source.svc.Garage, sc)
			checkReleaseHistory(t, source, sc, generator.ID, false)

			dest := newGarageFixture(t, dialect, dsn, garageM5Version)
			dc, unused := usageFixture(t, dest)
			require.NoError(t, dest.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, unused.ID, true))
			result := importReminderFixture(t, dest, dc, data)
			require.Equal(t, "completed", result.Status, result.Error)
			dest = dest.restart()
			checkReleaseGarageList(t, dest.svc.Garage, dc)
			restored, err := dest.client.Entity.Query().Where(entity.Name(generator.Name), entity.HasGroupWith(group.ID(dc.GID))).Only(dc)
			require.NoError(t, err)
			require.NotEqual(t, generator.ID, restored.ID)
			_, err = dest.svc.Garage.ServiceHistory(dc, generator.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
			require.Error(t, err)
			verifyReleaseRecovery(t, dest, dc, restored.ID)
		})
	}
}

func checkReleaseGarageList(t *testing.T, g *GarageService, sc Context) {
	t.Helper()
	page, err := g.Vehicles(sc, repo.VehicleQuery{Limit: 10}, false, false)
	require.NoError(t, err)
	require.True(t, page.Enabled)
	require.Len(t, page.Vehicles, len(garageReleaseVehicles))
}

const releaseEvidenceTitle = "Synthetic service statement"
const releaseEvidenceOriginal = "Synthetic Garage release evidence."
const releasePriorPayer = "previous_owner"
const releaseHistoricalPrecision = "month"

func seedReleaseRecovery(t *testing.T, f garageFixture, sc Context, item uuid.UUID) []byte {
	t.Helper()
	doc, err := f.repos.Attachments.Create(sc, item, repo.ItemCreateAttachment{
		Title: releaseEvidenceTitle, Content: bytes.NewBufferString(releaseEvidenceOriginal),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	history, err := f.svc.Garage.SaveHistoricalService(sc, item, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-prior-owner"}, Title: "Previous-owner oil change",
		HistoricalDate: garage.HistoricalDate{Precision: releaseHistoricalPrecision, DateFrom: "2023-12-01", DateTo: "2023-12-31"},
		Confidence:     "verified", Provenance: "invoice",
		ServiceCost: garage.ServiceCost{Payer: releasePriorPayer, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(3200))},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, releasePriorPayer, history.Payer)
	visit, err := f.svc.Garage.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-diy"}, Title: "DIY generator service", Date: "2024-02-29",
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(1800))},
		Lines:       []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
		Evidence:    []repo.EvidenceLink{{AttachmentID: doc.ID, Kind: "receipt"}},
	}, false, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, visit.EntryID)
	meter, err := f.svc.Garage.SaveMeter(sc, item, uuid.Nil, repo.MeterUpdate{
		RequestKey: "m13-generator-hours", MeterSettings: repo.MeterSettings{Name: "Generator run hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = f.svc.Garage.RecordReading(sc, testCounterReading(item, meter.ID, "2024-02-29", "25", "h", "m13-first-hours"), usageTestNow)
	require.NoError(t, err)
	change := testCounterReading(item, meter.ID, "2025-02-28", "75", "h", "m13-second-hours")
	reading, err := f.svc.Garage.RecordReading(sc, change, usageTestNow)
	require.NoError(t, err)
	change.ReadingID = reading.ID
	change.Update.ExpectedRevision = reading.Revision
	change.Update.RequestKey, change.Update.RawValue, change.Update.Reason = "m13-correct-hours", "70", "Transcription check"
	_, err = f.svc.Garage.RecordReading(sc, change, usageTestNow)
	require.NoError(t, err)

	setupReleaseReminder(t, f, sc, item)
	clock := func() time.Time { return usageTestNow }
	stopped := f
	exports := f.svc.Exports
	stopped.svc = New(f.repos, WithGarageConfig(config.GarageConf{EmergencyStop: true}),
		WithExportPlumbing(exports.bus, f.client, exports.storage, exports.pubSubConn, exports.dialect))
	visible, err := stopped.svc.Garage.Vehicle(sc, item, false, false)
	require.NoError(t, err)
	require.False(t, visible.CanWrite)
	_, err = stopped.svc.Garage.SaveMeter(sc, item, uuid.Nil, repo.MeterUpdate{
		RequestKey: "m13-write-while-paused", MeterSettings: repo.MeterSettings{Name: "Hour meter", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"},
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageEmergencyStop)
	require.NoError(t, stopped.svc.BackgroundService.sweepGarageReminders(sc, clock, rejectReleaseDispatch(t), true))
	data := exportReminderFixture(t, stopped, sc)

	// A live sweep with the same clock and destination must have work to do.
	// This catches a fixture that would pass even without the emergency stop.
	deliveries := 0
	require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, clock, func(context.Context, reminders.Dispatch) reminders.Result {
		deliveries++
		return reminders.Accepted
	}, true))
	require.Positive(t, deliveries)

	// Missing originals must make a new backup fail. Retain the successful
	// backup in memory to prove the existing copy still restores the bytes.
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = bucket.Close() })
	key := f.repos.Attachments.GetFullPath(doc.Path)
	require.NoError(t, bucket.Delete(sc, key))
	_, _, err = f.svc.Exports.buildArtifact(sc, uuid.New(), sc.GID)
	require.ErrorContains(t, err, "read attachment "+doc.ID.String())
	return data
}

func checkReleaseHistory(t *testing.T, f garageFixture, sc Context, item uuid.UUID, restored bool) {
	t.Helper()
	history, err := f.svc.Garage.ServiceHistory(sc, item, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, history.Historical, 1)
	require.Equal(t, releasePriorPayer, history.Historical[0].Payer)
	require.Equal(t, "2023-12-31", history.Historical[0].DateTo)
	require.Len(t, history.Visits, 1)
	require.Equal(t, "2024-02-29", history.Visits[0].Date)
	require.Equal(t, int64(1800), *history.Visits[0].TotalMinor)
	visit, err := f.svc.Garage.ServiceVisit(sc, item, history.Visits[0].ID)
	require.NoError(t, err)
	require.Len(t, visit.Evidence, 1)
	entries, err := f.repos.MaintEntry.GetMaintenanceByItemID(sc, sc.GID, item, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.InDelta(t, 18, entries[0].Cost, 0.000001)
	meters, err := f.svc.Garage.Meters(sc, item, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, meters.Meters, 1)
	meter := meters.Meters[0].ID
	readings, err := f.svc.Garage.MeterHistory(sc, item, meter, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, readings.Readings, 2)
	latest := readings.Readings[0]
	require.Equal(t, "70", latest.RawValue)
	require.Equal(t, "45", latest.Known)
	audit, err := f.svc.Garage.ReadingCorrections(sc, item, meter, latest.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, audit.Corrections, 1)
	require.Equal(t, restored, audit.Corrections[0].Historical)
	require.Equal(t, "75", audit.Corrections[0].Before.RawValue)
	require.Equal(t, "70", audit.Corrections[0].After.RawValue)
}

func verifyReleaseRecovery(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	checkReleaseHistory(t, f, sc, item, true)
	doc, err := f.client.Attachment.Query().Where(attachment.Title(releaseEvidenceTitle)).Only(sc)
	require.NoError(t, err)
	key, err := f.repos.Attachments.AttachmentBlobKey(sc.GID, doc.Path, doc.MimeType)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = bucket.Close() })
	original, err := bucket.ReadAll(sc, key)
	require.NoError(t, err)
	require.Equal(t, releaseEvidenceOriginal, string(original))

	status, err := f.svc.Garage.ReminderStatus(sc)
	require.NoError(t, err)
	require.True(t, status.Paused && status.RestoreReview)
	_, err = f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Restored fixture destination", URL: "restore-stub", IsActive: true,
	})
	require.NoError(t, err)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	require.NoError(t, f.svc.BackgroundService.sweepGarageReminders(sc, func() time.Time { return usageTestNow.Add(48 * time.Hour) }, rejectReleaseDispatch(t), true))
	status, err = f.svc.Garage.ReminderStatus(sc)
	require.NoError(t, err)
	require.False(t, status.Paused || status.RestoreReview)
}

func rejectReleaseDispatch(t *testing.T) garageReminderSender {
	t.Helper()
	return func(context.Context, reminders.Dispatch) reminders.Result {
		t.Error("unexpected reminder delivery")
		return reminders.Unknown
	}
}
