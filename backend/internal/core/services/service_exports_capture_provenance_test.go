package services

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Construct ordinary accepted captures via the service and export real ZIPs.
// Alter just the archived relationships to make otherwise-valid facts impossible.
func TestArchiveCaptureProvenance(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { testArchiveCaptureProvenance(t, dialect) })
	}
}

func testArchiveCaptureProvenance(t *testing.T, dialect string) {
	t.Helper()
	const archiveCaptureHistoryProvenance = "other"
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx, item := usageFixture(t, f)
	g := f.svc.Garage
	_, err := g.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: captureFixtureVehicleKind, RequestKey: "archive-provenance-vehicle"}, usageTestNow)
	require.NoError(t, err)
	settings := repo.MeterSettings{Name: "Original odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true}
	meter, err := g.SaveMeter(ctx, item.ID, uuid.Nil, repo.MeterUpdate{MeterSettings: settings, RequestKey: "archive-old-meter"}, usageTestNow)
	require.NoError(t, err)
	source := captureAttachmentFixture(t, f, ctx, item, "archive-provenance.csv", []byte("kind,date,value,unit,title,source_id\nreading,2025-06-15,1500,mi,,archive-reading\nhistory,2024-01-02,,,Prior inspection,archive-history\n"))
	draft, err := g.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: source}, usageTestNow)
	require.NoError(t, err)
	_, err = g.ConfirmCapture(ctx, item.ID, draft.ID, CaptureConfirmation{RequestKey: "archive-provenance-confirm", Reviewed: true, Decisions: []CaptureDecision{
		{Row: 2, Reading: captureObservation("2025-06-15", "1500")},
		{Row: 3, History: &repo.HistoricalServiceInput{Title: "Prior inspection", HistoricalDate: garage.HistoricalDate{Precision: scheduleTestCost},
			ServiceCost: garage.ServiceCost{Payer: capturePriorOwner, CostKind: scheduleTestCost}, Confidence: captureReportedConfidence, Provenance: archiveCaptureHistoryProvenance}},
	}}, usageTestNow)
	require.NoError(t, err)
	// The original capture remains legitimate after its primary meter changes.
	settings.Primary = false
	_, err = g.SaveMeter(ctx, item.ID, meter.ID, repo.MeterUpdate{MeterSettings: settings, RequestKey: "retire-primary-meter", ExpectedRevision: meter.Revision}, usageTestNow)
	require.NoError(t, err)
	settings.Primary, settings.Name = true, "Replacement primary"
	_, err = g.SaveMeter(ctx, item.ID, uuid.Nil, repo.MeterUpdate{MeterSettings: settings, RequestKey: "replacement-primary-meter"}, usageTestNow)
	require.NoError(t, err)

	readingSource, err := f.client.CaptureSource.Query().Where(capturesource.EntityID(item.ID), capturesource.UsageReadingIDNotNil()).Only(ctx)
	require.NoError(t, err)
	historySource, err := f.client.CaptureSource.Query().Where(capturesource.EntityID(item.ID), capturesource.HistoricalEventIDNotNil()).Only(ctx)
	require.NoError(t, err)
	gift := dispositionVehicle(t, f, ctx, "Archive disposed fixture")
	importDisposition(t, f, ctx, gift, "gift,unknown,,0")

	visit, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "archive-provenance-visit"},
		Title: "Documented service", Date: "2026-05-01", ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)}}, false, usageTestNow)
	require.NoError(t, err)
	// A capture original/document may legitimately have been deleted. Retained
	// provenance may have nil references and is not required to recreate them.
	visitSource, err := f.client.CaptureSource.Create().SetGroupID(ctx.GID).SetEntityID(item.ID).SetServiceVisitID(visit.ID).
		SetDigest(strings.Repeat("a", 64)).SetSourceKey(strings.Repeat("b", 64)).SetTask(captureInvoiceCategory).
		SetProvider(config.OpenRouterCaptureProvider).SetModel("fixture-model").SetSourceLocation("pages:1").Save(ctx)
	require.NoError(t, err)
	link, err := f.repos.Attachments.CreateExternalLink(ctx, item.ID, "https://example.test/receipt", "External source", repo.MimeTypeLinkURL, attachment.TypeManual)
	require.NoError(t, err)

	hours := archiveCaptureMeterReading(t, f, ctx, item.ID, garage.Duration, garage.Counter, "h", "hours")
	trips := archiveCaptureMeterReading(t, f, ctx, item.ID, garage.Distance, garage.Trips, "mi", "trips")
	generic, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Nonvehicle distance fixture", Quantity: 1})
	require.NoError(t, err)
	distance := archiveCaptureMeterReading(t, f, ctx, generic.ID, garage.Distance, garage.Counter, "mi", "nonvehicle")
	raw := exportReminderFixture(t, f, ctx)

	valid := archiveCaptureRestore(t, f, ctx, raw)
	require.Equal(t, "completed", valid.job.Status, valid.job.Error)
	restored, err := f.client.CaptureSource.Query().Where(capturesource.GroupID(valid.gid), capturesource.SourceKey(readingSource.SourceKey)).Only(ctx)
	require.NoError(t, err)
	restoredReading, err := f.client.UsageReading.Get(ctx, *restored.UsageReadingID)
	require.NoError(t, err)
	restoredMeter, err := f.client.UsageMeter.Get(ctx, restoredReading.MeterID)
	require.NoError(t, err)
	require.Equal(t, usagemeter.DimensionDistance, restoredMeter.Dimension)
	require.Equal(t, usagemeter.ModeCounter, restoredMeter.Mode)
	require.False(t, restoredMeter.IsPrimary)
	require.NotEqual(t, meter.ID, restoredMeter.ID)
	restoredVisitSource, err := f.client.CaptureSource.Query().Where(capturesource.GroupID(valid.gid), capturesource.SourceKey(visitSource.SourceKey)).Only(ctx)
	require.NoError(t, err)
	require.NotNil(t, restoredVisitSource.ServiceVisitID)
	require.Nil(t, restoredVisitSource.AttachmentID)
	require.Nil(t, restoredVisitSource.DocumentID)
	require.Equal(t, 5, f.client.CaptureSource.Query().Where(capturesource.GroupID(valid.gid)).CountX(ctx))

	cases := []struct {
		name, table string
		id          uuid.UUID
		change      func(map[string]any)
	}{
		{"disposition_without_disposition", entitiesTable, gift.ID, func(row map[string]any) {
			row["garage_disposition_kind"], row["garage_disposition_precision"] = "", ""
			row["garage_disposition_date"], row["garage_disposition_notes"] = "", ""
			row["garage_sale_price_known"], row["sold_date"], row["sold_price"] = false, nil, 0
		}},
		{"duration_counter", capturesource.Table, readingSource.ID, func(row map[string]any) { row[capturesource.FieldUsageReadingID] = hours.String() }},
		{"distance_trips", capturesource.Table, readingSource.ID, func(row map[string]any) { row[capturesource.FieldUsageReadingID] = trips.String() }},
		{"nonvehicle_distance_counter", capturesource.Table, readingSource.ID, func(row map[string]any) {
			row[capturesource.FieldEntityID], row[capturesource.FieldUsageReadingID] = generic.ID.String(), distance.String()
			row[capturesource.FieldAttachmentID], row[capturesource.FieldDocumentID] = nil, nil
		}},
		{"external_attachment", capturesource.Table, visitSource.ID, func(row map[string]any) { row[capturesource.FieldAttachmentID] = link.ID.String() }},
		{"odometer_visit", capturesource.Table, visitSource.ID, func(row map[string]any) { row[capturesource.FieldTask] = config.CaptureOdometer }},
		{"csv_visit", capturesource.Table, visitSource.ID, func(row map[string]any) { row[capturesource.FieldTask] = "csv" }},
		{"odometer_history", capturesource.Table, historySource.ID, func(row map[string]any) { row[capturesource.FieldTask] = config.CaptureOdometer }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := rewriteCaptureProvenanceRow(t, raw, tc.table, tc.id, tc.change)
			rejected := archiveCaptureRestore(t, f, ctx, archive)
			require.Equal(t, "failed", rejected.job.Status, rejected.job.Error)
			require.Contains(t, rejected.job.Error, "restore capture provenance")
			ready, err := f.svc.Exports.IsGroupReadyForImport(ctx, rejected.gid)
			require.NoError(t, err)
			require.True(t, ready, "invalid archive must not change its destination")
		})
	}
}

func archiveCaptureMeterReading(t *testing.T, f garageFixture, ctx Context, item uuid.UUID, dimension garage.Dimension, mode garage.MeterMode, unit, name string) uuid.UUID {
	t.Helper()
	meter, err := f.svc.Garage.SaveMeter(ctx, item, uuid.Nil, repo.MeterUpdate{RequestKey: "meter-" + name, MeterSettings: repo.MeterSettings{
		Name: name, Dimension: dimension, Mode: mode, DisplayUnit: unit}}, usageTestNow)
	require.NoError(t, err)
	change := testCounterReading(item, meter.ID, "2026-05-01", "12", unit, "read-"+name)
	if mode == garage.Trips {
		change.Update.TripStart = &garage.UsagePoint{Date: "2026-04-30", Order: 1}
	}
	reading, err := f.svc.Garage.RecordReading(ctx, change, usageTestNow)
	require.NoError(t, err)
	return reading.ID
}

type archiveCaptureRestoreResult struct {
	gid uuid.UUID
	job repo.ExportOut
}

func archiveCaptureRestore(t *testing.T, f garageFixture, ctx Context, data []byte) archiveCaptureRestoreResult {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(ctx, "Capture provenance restore", ctx.UID)
	require.NoError(t, err)
	dest := ctx
	dest.GID = dst.ID
	return archiveCaptureRestoreResult{gid: dst.ID, job: importReminderFixture(t, f, dest, data)}
}

func rewriteCaptureProvenanceRow(t *testing.T, raw []byte, table string, id uuid.UUID, change func(map[string]any)) []byte {
	t.Helper()
	return rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name != table+".json" {
			return data
		}
		var rows []map[string]any
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		require.NoError(t, decoder.Decode(&rows))
		changed := 0
		for _, row := range rows {
			if row["id"] == id.String() {
				change(row)
				changed++
			}
		}
		require.Equal(t, 1, changed)
		out, err := json.Marshal(rows)
		require.NoError(t, err)
		return out
	})
}
