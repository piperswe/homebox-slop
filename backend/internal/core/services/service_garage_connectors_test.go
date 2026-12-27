package services

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageconnectordraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagereminderrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestConnectorMigrationsAndArchive(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, tc := range []struct {
			name    string
			version int64
		}{{"fresh", 0}, {"upgrade", 20261231000018}} {
			t.Run(dialect+"/"+tc.name, func(t *testing.T) {
				f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), tc.version)
				checkConnectorArchive(t, f)
			})
		}
	}
}

func TestConnectorsRejectFormerVehicles(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, _ := usageFixture(t, f)
			svc, now := f.svc.Garage, usageTestNow
			for _, disposition := range []garage.DispositionFields{
				{Kind: garage.DispositionSale, Precision: garage.DispositionDay, Date: "2026-11-04"},
				{Kind: garage.DispositionSale, Precision: garage.DispositionMonth, Date: "2026-11"},
				{Kind: garage.DispositionSale, Precision: garage.DispositionYear, Date: "2025"},
				{Kind: garage.DispositionSale, Precision: garage.DispositionUndated},
			} {
				t.Run(string(disposition.Precision), func(t *testing.T) {
					precision := string(disposition.Precision)
					item := dispositionVehicle(t, f, sc, "Connector sale "+precision)
					meter, err := svc.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{
						RequestKey: "disposition connector meter " + precision, MeterSettings: repo.MeterSettings{
							Name: "Sale fixture distance", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", Primary: true,
						},
					}, now)
					require.NoError(t, err)
					bmw := repo.ConnectorGrantInput{Source: garage.ConnectorBMW, MeterID: &meter.ID, Consent: true,
						AllowReadings: true, AllowSummary: true, ExpiresAt: now.Add(time.Hour)}
					bmwGrant, err := svc.IssueConnectorGrant(sc, item.ID, uuid.Nil, bmw, now)
					require.NoError(t, err)
					obd := repo.ConnectorGrantInput{Source: garage.ConnectorOBD, Consent: true, ExpiresAt: bmw.ExpiresAt}
					obdGrant, err := svc.IssueConnectorGrant(sc, item.ID, uuid.Nil, obd, now)
					require.NoError(t, err)
					bmwDigest, err := svc.AuthorizeConnectorRequest(sc, bmwGrant.Secret, now)
					require.NoError(t, err)
					obdDigest, err := svc.AuthorizeConnectorRequest(sc, obdGrant.Secret, now)
					require.NoError(t, err)

					report, err := svc.OwnershipCosts(sc, item.ID, repo.OwnershipFilter{}, now)
					require.NoError(t, err)
					require.NotNil(t, report.ItemUpdatedAt)
					_, err = svc.SaveDisposition(sc, item.ID, repo.DispositionInput{DispositionFields: disposition,
						ReviewDisposition: true, ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "record connector sale " + precision}, now)
					require.NoError(t, err)
					vehicle, err := svc.Vehicle(sc, item.ID, false, false)
					require.NoError(t, err)
					require.Equal(t, garage.Former, vehicle.Lifecycle)

					_, err = svc.IngestConnectorReading(sc, bmwDigest, garage.ConnectorReading{ObservedAt: now, Value: "1000", Unit: "km"}, now)
					require.ErrorIs(t, err, repo.ErrConnectorForbidden)
					_, err = svc.ConnectorSummary(sc, bmwDigest, now)
					require.ErrorIs(t, err, repo.ErrConnectorForbidden)
					_, err = svc.IngestConnectorDiagnostics(sc, obdDigest, garage.ConnectorDiagnostics{ObservedAt: now, Codes: []string{"P0100"}}, now)
					require.ErrorIs(t, err, repo.ErrConnectorForbidden)
					_, err = svc.IssueConnectorGrant(sc, item.ID, obdGrant.Grant.ID, obd, now)
					require.ErrorIs(t, err, repo.ErrGarageIdentity)
				})
			}
		})
	}
}

func TestConnectorExpiryAcrossOffsets(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			svc := f.svc.Garage
			now := usageTestNow.UTC()
			_, err := svc.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: "offset vehicle"}, now)
			require.NoError(t, err)
			expiry := now.Add(time.Hour)
			west := time.FixedZone("west", -6*60*60)
			east := time.FixedZone("east", 9*60*60)
			grant, err := svc.IssueConnectorGrant(sc, item.ID, uuid.Nil, repo.ConnectorGrantInput{
				Source: garage.ConnectorOBD, Consent: true, ExpiresAt: expiry,
			}, now.In(west))
			require.NoError(t, err)
			digest, err := svc.AuthorizeConnectorRequest(sc, grant.Secret, now.In(east))
			require.NoError(t, err)
			sample := garage.ConnectorDiagnostics{ObservedAt: now, Codes: []string{"P0101"}}
			_, err = svc.IngestConnectorDiagnostics(sc, digest, sample, now.In(east))
			require.NoError(t, err)
			_, err = svc.AuthorizeConnectorRequest(sc, grant.Secret, expiry.In(west))
			require.ErrorIs(t, err, repo.ErrConnectorUnauthorized)
			_, err = svc.IngestConnectorDiagnostics(sc, digest, sample, expiry.In(west))
			require.ErrorIs(t, err, repo.ErrConnectorUnauthorized)

			view, err := svc.Connectors(sc, item.ID, now.In(west))
			require.NoError(t, err)
			require.Len(t, view.Drafts, 1)
			currentDraft := view.Drafts[0]
			// Exercise a stored expiry from before UTC normalization.
			legacyCode := "P0102"
			legacy, err := f.client.GarageConnectorDraft.Create().SetGrantID(grant.Grant.ID).
				SetFingerprint(garage.ConnectorFingerprint(legacyCode)).SetCodes([]string{legacyCode}).
				SetObservedAt(now).SetExpiresAt(expiry.In(west)).SetReason(garageconnectordraft.ReasonDiagnostics).Save(sc)
			require.NoError(t, err)
			view, err = svc.Connectors(sc, item.ID, expiry.Add(-time.Second).In(east))
			require.NoError(t, err)
			require.Len(t, view.Drafts, 2)
			view, err = svc.Connectors(sc, item.ID, expiry.In(east))
			require.NoError(t, err)
			require.Equal(t, []repo.ConnectorDraftView{currentDraft}, view.Drafts)
			err = svc.DismissConnectorDraft(sc, item.ID, legacy.ID, expiry.In(east))
			require.True(t, ent.IsNotFound(err), "%v", err)
			require.NoError(t, f.repos.Garage.PurgeConnectorDrafts(sc, expiry.Add(-time.Second).In(east)))
			_, err = f.client.GarageConnectorDraft.Get(sc, legacy.ID)
			require.NoError(t, err)
			require.NoError(t, f.repos.Garage.PurgeConnectorDrafts(sc, expiry.In(east)))
			_, err = f.client.GarageConnectorDraft.Get(sc, legacy.ID)
			require.True(t, ent.IsNotFound(err), "%v", err)
		})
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
		MeterSettings: repo.MeterSettings{Name: "Connector odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", Primary: true}}, now)
	require.NoError(t, err)
	input := repo.ConnectorGrantInput{Source: garage.ConnectorBMW, MeterID: &meter.ID, AllowReadings: true,
		Consent: true, ExpiresAt: now.Add(24 * time.Hour)}
	issued, err := service.IssueConnectorGrant(sc, item.ID, uuid.Nil, input, now)
	require.NoError(t, err)
	digest, err := service.AuthorizeConnectorRequest(sc, issued.Secret, now)
	require.NoError(t, err)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	setRemindersPaused := func(paused bool) {
		t.Helper()
		_, err := f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: collection.Currency,
			Garage: &repo.GarageSettingsUpdate{RemindersPaused: &paused}})
		require.NoError(t, err)
	}
	generation := func() int64 {
		t.Helper()
		run, err := f.client.GarageReminderRun.Query().Where(garagereminderrun.GroupID(sc.GID)).Only(sc)
		require.NoError(t, err)
		return run.DesiredGeneration
	}
	setRemindersPaused(false)
	beforeReading := generation()
	sample := garage.ConnectorReading{ObservedAt: now.Add(-time.Hour), Value: "6000", Unit: "km"}
	status, err := service.IngestConnectorReading(sc, digest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "accepted", status.Status)
	require.Equal(t, beforeReading+1, generation())
	status, err = service.IngestConnectorReading(sc, digest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "duplicate", status.Status)
	status, err = service.IngestConnectorReading(sc, digest,
		garage.ConnectorReading{ObservedAt: now.Add(-30 * time.Minute), Value: "6001", Unit: "km"}, now)
	require.NoError(t, err)
	require.Equal(t, "sampled", status.Status)
	status, err = service.IngestConnectorReading(sc, digest,
		garage.ConnectorReading{ObservedAt: now.Add(-time.Minute), Value: "6", Unit: "km"}, now)
	require.NoError(t, err)
	require.Equal(t, "quarantined", status.Status)
	require.Equal(t, beforeReading+1, generation())
	confirmed := checkConnectorDiagnosticDraft(t, f, sc, item.ID, digest, now)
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
	issue, err := f.client.GarageIssue.Query().Where(garageissue.EntityID(newItem.ID)).Only(sc)
	require.NoError(t, err)
	require.NotEqual(t, confirmed.IssueID, issue.ID)
	observation, err := f.client.GarageObservation.Query().Where(garageobservation.IssueID(issue.ID)).Only(sc)
	require.NoError(t, err)
	require.NotEqual(t, confirmed.ID, observation.ID)
	require.Equal(t, confirmed.Source, observation.Source)
	require.Equal(t, confirmed.Date, observation.Date)
	require.Equal(t, confirmed.Codes, observation.Codes)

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

	setRemindersPaused(true)
	pausedGeneration := generation()
	nextDay := now.Add(6 * time.Hour)
	status, err = service.IngestConnectorReading(sc, digest,
		garage.ConnectorReading{ObservedAt: nextDay, Value: "6010", Unit: "km"}, nextDay)
	require.NoError(t, err)
	require.Equal(t, "accepted", status.Status)
	require.Equal(t, pausedGeneration, generation())

	require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
	_, err = service.AuthorizeConnectorRequest(sc, issued.Secret, now)
	require.ErrorIs(t, err, repo.ErrConnectorUnauthorized)
	count, err = f.client.GarageConnectorDraft.Query().Count(sc)
	require.NoError(t, err)
	require.Zero(t, count)
}

func checkConnectorDiagnosticDraft(t *testing.T, f garageFixture, sc Context, itemID uuid.UUID, readingDigest []byte, now time.Time) *ent.GarageObservation {
	t.Helper()
	const oxygenSensorCode = "P0133"
	r := f.repos.Garage
	svc := f.svc.Garage
	input := repo.ConnectorGrantInput{Source: garage.ConnectorOBD, Consent: true, ExpiresAt: now.Add(time.Hour)}
	issued, err := svc.IssueConnectorGrant(sc, itemID, uuid.Nil, input, now)
	require.NoError(t, err)
	digest, err := svc.AuthorizeConnectorRequest(sc, issued.Secret, now)
	require.NoError(t, err)
	sample := garage.ConnectorDiagnostics{ObservedAt: now.Add(-time.Minute), Codes: []string{"U0100", oxygenSensorCode, oxygenSensorCode}}
	status, err := r.IngestConnectorDiagnostics(sc, digest, sample, now)
	require.NoError(t, err)
	require.Equal(t, "quarantined", status.Status)
	status, err = r.IngestConnectorDiagnostics(sc, digest, garage.ConnectorDiagnostics{
		ObservedAt: now, Codes: []string{oxygenSensorCode, "U0100"},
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
	view, err := r.Connectors(sc, sc.GID, itemID, now)
	require.NoError(t, err)
	var draftID uuid.UUID
	for _, draft := range view.Drafts {
		if draft.Source == garage.ConnectorOBD {
			draftID = draft.ID
			require.Equal(t, []string{oxygenSensorCode, "U0100"}, draft.Codes)
		}
	}
	require.NotEqual(t, uuid.Nil, draftID)
	observationCount, err := f.client.GarageObservation.Query().Count(sc)
	require.NoError(t, err)
	require.Zero(t, observationCount)
	issue, err := svc.SaveIssue(sc, itemID, uuid.Nil, repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "connector-issue"}, Title: "Inspect hesitation", FirstDate: issueDay, Severity: "moderate",
	}, now)
	require.NoError(t, err)
	priorIssue, err := f.client.GarageIssue.Get(sc, issue.ID)
	require.NoError(t, err)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Other diagnostic item", Quantity: 1})
	require.NoError(t, err)
	wrongIssue, err := svc.SaveIssue(sc, other.ID, uuid.Nil, repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "other-connector-issue"}, Title: "Other item's issue", FirstDate: issueDay, Severity: "moderate",
	}, now)
	require.NoError(t, err)
	inputConfirm := repo.ConnectorDiagnosticApproval{IssueID: issue.ID, RequestKey: "confirmed-codes"}
	_, err = svc.ConfirmConnectorDiagnostic(sc, itemID, draftID, inputConfirm, now)
	require.ErrorIs(t, err, garage.ErrConnectorInput)
	inputConfirm.Confirmed = true
	wrong := inputConfirm
	wrong.IssueID = wrongIssue.ID
	_, err = svc.ConfirmConnectorDiagnostic(sc, itemID, draftID, wrong, now)
	require.True(t, ent.IsNotFound(err), "%v", err)
	abort := errors.New("fixture rollback")
	_, _, err = svc.Command(sc, sc.GID, now, repo.GarageCommand{Caller: "connector-test", Name: "abort-promotion", Key: "draft", Digest: "aborted-promotion"}, func(tx *ent.Tx) (string, error) {
		id, err := r.ConfirmConnectorDiagnostic(sc, tx, sc.GID, itemID, draftID, inputConfirm, now)
		if err != nil {
			return "", err
		}
		if id == uuid.Nil {
			return "", errors.New("rollback fixture did not record an observation")
		}
		return "", abort
	})
	require.ErrorIs(t, err, abort)
	observationCount, err = f.client.GarageObservation.Query().Count(sc)
	require.NoError(t, err)
	require.Zero(t, observationCount)
	afterRollback, err := r.Connectors(sc, sc.GID, itemID, now)
	require.NoError(t, err)
	require.Equal(t, view, afterRollback)
	type approvalResult struct {
		confirmation repo.ConnectorDiagnosticConfirmation
		err          error
	}
	approvals := make(chan approvalResult, 2)
	for range cap(approvals) {
		go func() {
			confirmation, err := svc.ConfirmConnectorDiagnostic(sc, itemID, draftID, inputConfirm, now)
			approvals <- approvalResult{confirmation, err}
		}()
	}
	confirmed, retry := <-approvals, <-approvals
	require.NoError(t, confirmed.err)
	require.NoError(t, retry.err)
	require.Equal(t, confirmed.confirmation, retry.confirmation)
	_, err = svc.ConfirmConnectorDiagnostic(sc, itemID, draftID, wrong, now)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)
	observation, err := f.client.GarageObservation.Query().Where(garageobservation.IssueID(issue.ID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, confirmed.confirmation.ObservationID, observation.ID)
	require.Equal(t, garage.ConnectorOBD.Label(), observation.Source)
	require.Equal(t, issueDay, observation.Date)
	require.Equal(t, []string{oxygenSensorCode, "U0100"}, observation.Codes)
	unchanged, err := f.client.GarageIssue.Get(sc, issue.ID)
	require.NoError(t, err)
	require.Equal(t, priorIssue.State, unchanged.State)
	require.Equal(t, priorIssue.Revision, unchanged.Revision)
	status, err = r.IngestConnectorDiagnostics(sc, digest, garage.ConnectorDiagnostics{ObservedAt: now, Codes: []string{"P0420"}}, now)
	require.NoError(t, err)
	require.Equal(t, "quarantined", status.Status)
	return observation
}
