package services

import (
	"archive/zip"
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"gocloud.dev/blob"
)

func TestConnectorMigrationsAndArchive(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, tc := range []struct {
			name    string
			version int64
		}{{"fresh", 0}, {"upgrade", 20261231000009}} {
			t.Run(dialect+"/"+tc.name, func(t *testing.T) {
				f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), tc.version)
				checkConnectorArchive(t, f)
			})
		}
	}
}

func checkConnectorArchive(t *testing.T, f garageFixture) {
	t.Helper()
	now := usageTestNow
	sc, item := usageFixture(t, f)
	service := f.svc.Garage
	_, err := service.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: "connector archive profile"}, now)
	require.NoError(t, err)
	meter, err := service.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "connector archive meter",
		MeterSettings: repo.MeterSettings{Name: "Odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", Primary: true}}, now)
	require.NoError(t, err)
	input := repo.ConnectorGrantInput{Source: garage.ConnectorBMW, MeterID: &meter.ID, AllowReadings: true,
		Consent: true, ExpiresAt: now.Add(24 * time.Hour)}
	issued, err := service.IssueConnectorGrant(sc, item.ID, uuid.Nil, input, now)
	require.NoError(t, err)
	digest, err := service.AuthorizeConnectorRequest(sc, issued.Secret, now)
	require.NoError(t, err)
	sample := garage.ConnectorReading{ObservedAt: now.Add(-time.Hour), Value: "6000", Unit: "km"}
	status, err := service.IngestConnectorReading(sc, digest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "accepted", status.Status)
	status, err = service.IngestConnectorReading(sc, digest,
		garage.ConnectorReading{ObservedAt: now.Add(-time.Minute), Value: "6", Unit: "km"}, now)
	require.NoError(t, err)
	require.Equal(t, "quarantined", status.Status)
	checkConnectorDiagnosticDraft(t, f, sc, item.ID, digest, now)
	before, err := f.repos.Garage.Connectors(sc, sc.GID, item.ID, now)
	require.NoError(t, err)
	require.Len(t, before.Grants, 2)
	require.Len(t, before.Drafts, 2)

	destination, err := f.repos.Groups.GroupCreate(sc, "Connector archive restore", sc.UID)
	require.NoError(t, err)
	archive, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, archive.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	contents, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	for _, file := range contents.File {
		require.NotContains(t, file.Name, "garage_connector")
	}
	key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), raw, nil))
	job, err := f.repos.Exports.CreateImport(sc, destination.ID, key, int64(len(raw)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, destination.ID, sc.UID, job.ID)
	restored, err := f.repos.Exports.Get(sc, destination.ID, job.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", restored.Status, restored.Error)

	newItem, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(sc)
	require.NoError(t, err)
	require.NotEqual(t, item.ID, newItem.ID)
	after, err := f.repos.Garage.Connectors(sc, destination.ID, newItem.ID, now)
	require.NoError(t, err)
	require.Empty(t, after.Grants)
	require.Empty(t, after.Drafts)
	restoredCtx := sc
	restoredCtx.GID = destination.ID
	meters, err := service.Meters(restoredCtx, newItem.ID, uuid.Nil, 10, now)
	require.NoError(t, err)
	require.Len(t, meters.Meters, 1)
	newMeterID := meters.Meters[0].ID
	require.NotEqual(t, meter.ID, newMeterID)
	reading, err := f.client.UsageReading.Query().Where(usagereading.MeterID(newMeterID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, garage.ConnectorBMW.Label(), reading.Source)
	require.Equal(t, sample.Value, reading.RawValue)
	require.NotNil(t, reading.SourceKey)
	require.Contains(t, *reading.SourceKey, sample.SourceKey())

	input.MeterID = &newMeterID
	reissued, err := service.IssueConnectorGrant(restoredCtx, newItem.ID, uuid.Nil, input, now)
	require.NoError(t, err)
	require.NotEqual(t, issued.Secret, reissued.Secret)
	require.NotEqual(t, issued.Grant.ID, reissued.Grant.ID)
	newDigest, err := service.AuthorizeConnectorRequest(restoredCtx, reissued.Secret, now)
	require.NoError(t, err)
	status, err = service.IngestConnectorReading(restoredCtx, newDigest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "duplicate", status.Status)
	sample.Value = "6001"
	_, err = service.IngestConnectorReading(restoredCtx, newDigest, sample, now)
	require.ErrorIs(t, err, repo.ErrConnectorConflict)
	count, err := f.client.UsageReading.Query().Where(usagereading.MeterID(newMeterID)).Count(sc)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
	_, err = service.AuthorizeConnectorRequest(sc, issued.Secret, now)
	require.ErrorIs(t, err, repo.ErrConnectorUnauthorized)
	count, err = f.client.GarageConnectorDraft.Query().Count(sc)
	require.NoError(t, err)
	require.Zero(t, count)
}

func checkConnectorDiagnosticDraft(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, readingDigest []byte, now time.Time) {
	t.Helper()
	r := f.repos.Garage
	input := repo.ConnectorGrantInput{Source: garage.ConnectorOBD, Consent: true, ExpiresAt: now.Add(time.Hour)}
	secret := "hbg_" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	digest := hasher.HashAPIKey(secret)
	_, err := r.IssueConnectorGrant(sc, sc.GID, itemID, uuid.Nil, input, digest, now)
	require.NoError(t, err)
	sample := garage.ConnectorDiagnostics{ObservedAt: now.Add(-time.Minute), Codes: []string{"U0100", "P0133", "P0133"}}
	status, err := r.IngestConnectorDiagnostics(sc, digest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "quarantined", status.Status)
	status, err = r.IngestConnectorDiagnostics(sc, digest, garage.ConnectorDiagnostics{
		ObservedAt: now, Codes: []string{"P0133", "U0100"},
	}, now)
	require.NoError(t, err)
	require.Equal(t, "duplicate", status.Status)
	status, err = r.IngestConnectorDiagnostics(sc, digest, garage.ConnectorDiagnostics{ObservedAt: now, Codes: []string{}}, now)
	require.NoError(t, err)
	require.Equal(t, "no_codes", status.Status)
	_, err = r.IngestConnectorDiagnostics(sc, readingDigest, sample, now)
	require.ErrorIs(t, err, repo.ErrConnectorForbidden)
	_, _, err = r.IngestConnectorReading(sc, digest, garage.ConnectorReading{ObservedAt: now, Value: "10", Unit: "km"}, now)
	require.ErrorIs(t, err, repo.ErrConnectorForbidden)
	_, err = r.ConnectorSummary(sc, digest, now)
	require.ErrorIs(t, err, repo.ErrConnectorForbidden)
}
