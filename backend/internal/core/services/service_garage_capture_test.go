package services

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

type captureFixtureProvider struct {
	calls  atomic.Int64
	fields []capture.Field
}

func (p *captureFixtureProvider) Extract(_ context.Context, _ string, pages []capture.Page) (capture.Extraction, error) {
	p.calls.Add(1)
	if p.fields != nil {
		return capture.Extraction{Fields: p.fields}, nil
	}
	return capture.Extraction{Fields: []capture.Field{
		{Kind: "odometer", Value: "2040", Page: pages[0].Number},
		{Kind: "unit", Value: "days", Page: pages[0].Number, Uncertain: true},
		{Kind: "vehicle", Value: "Other fixture vehicle", Page: pages[0].Number},
	}}, nil
}

const (
	captureFixtureVehicleKind = "automobile"
	captureReportedConfidence = "reported"
	capturePriorOwner         = "previous_owner"
)

func TestGarageCaptureDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000010)
			ctx, item := usageFixture(t, f)
			_, err := f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{
				Kind: captureFixtureVehicleKind, RequestKey: "capture-fixture-profile",
			}, usageTestNow)
			require.NoError(t, err)
			meter, err := f.svc.Garage.SaveMeter(ctx, item.ID, uuid.Nil, repo.MeterUpdate{
				RequestKey: "capture-fixture-meter", MeterSettings: repo.MeterSettings{
					Name: testOdometerLabel, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true,
				},
			}, usageTestNow)
			require.NoError(t, err)
			checkConsentedCapture(t, f, ctx, item)
			checkCSVConfirmation(t, f, ctx, item)
			checkCaptureAppointment(t, f, ctx, item, meter.ID)
			checkCaptureVisit(t, f, ctx, item, meter.ID)
			checkCaptureArchive(t, f, ctx)
		})
	}
}

func captureAttachmentFixture(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, name string, data []byte) uuid.UUID {
	t.Helper()
	doc, err := f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{
		Title: name, Content: bytes.NewReader(data),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)
	return doc.ID
}

func checkConsentedCapture(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	configured := config.CaptureModel{Provider: "openrouter", Model: "openai/gpt-4.1-mini", Vision: true}
	fake := &captureFixtureProvider{}
	s := f.svc.Garage
	s.capture.models[config.CaptureOdometer] = []config.CaptureModel{configured}
	s.capture.clients[configured] = fake

	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 80, 40))))
	attachmentID := captureAttachmentFixture(t, f, ctx, item, "fixture-dashboard.png", original.Bytes())
	foreign, err := f.repos.Groups.GroupCreate(ctx, "Other household", uuid.Nil)
	require.NoError(t, err)
	other := ctx
	other.GID = foreign.ID
	selection := CaptureSelection{AttachmentID: attachmentID, Task: config.CaptureOdometer}
	_, err = s.PreviewCapture(other, item.ID, selection)
	require.Error(t, err)
	preview, err := s.PreviewCapture(ctx, item.ID, selection)
	require.NoError(t, err)
	require.Equal(t, []int{1}, preview.ImagePages)
	request := CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: configured.Provider, Token: preview.Token}
	_, err = s.RunCapture(ctx, item.ID, request, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureConsent)
	require.Zero(t, fake.calls.Load())
	request.Consent = true
	stale := request
	stale.Token = strings.Repeat("0", 64)
	_, err = s.RunCapture(ctx, item.ID, stale, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureConsent)
	require.Zero(t, fake.calls.Load())

	draft, err := s.RunCapture(ctx, item.ID, request, usageTestNow)
	require.NoError(t, err)
	require.EqualValues(t, 1, fake.calls.Load())
	require.Len(t, draft.Warnings, 3)
	require.Zero(t, f.client.UsageReading.Query().CountX(ctx))
	require.Zero(t, f.client.ServiceVisit.Query().CountX(ctx))
	refs, err := s.CaptureDrafts(ctx, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, draft.ID, refs[0].ID)
	_, err = s.CaptureDraft(other, item.ID, draft.ID, usageTestNow)
	require.Error(t, err)

	input := CaptureConfirmation{RequestKey: "confirmed-dashboard", Decisions: []CaptureDecision{
		{Reading: captureObservation("2025-08-07", "2040")},
	}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureReview)
	input.Reviewed = true
	const attempts = 2
	var wg sync.WaitGroup
	results := make([]CaptureAcceptance, attempts)
	failures := make([]error, attempts)
	for i := range attempts {
		wg.Go(func() { results[i], failures[i] = s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow) })
	}
	wg.Wait()
	for i := range attempts {
		require.NoError(t, failures[i])
		require.Equal(t, results[0], results[i])
	}
	require.Equal(t, 1, f.client.UsageReading.Query().CountX(ctx))
	require.Equal(t, 1, f.client.CaptureSource.Query().CountX(ctx))
	require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))

	again, err := s.RunCapture(ctx, item.ID, request, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, again.Warnings, warnDuplicateFile)
	input.RequestKey = "second-dashboard"
	_, err = s.ConfirmCapture(ctx, item.ID, again.ID, input, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	require.NoError(t, s.DismissCaptureDraft(ctx, item.ID, again.ID))
	require.Equal(t, 1, f.client.CaptureSource.Query().CountX(ctx))
}

func captureObservation(day, value string) *garage.UsageObservation {
	return &garage.UsageObservation{At: garage.UsagePoint{Date: day, Order: 1}, Unit: "mi", RawValue: value}
}

func checkCSVConfirmation(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	s := f.svc.Garage
	src := captureAttachmentFixture(t, f, ctx, item, "service-history.csv", []byte(
		"kind,date,value,unit,title,source_id\nreading,2025-07-20,1700,mi,,a\nreading,2025-06-15,1500,mi,,b\nhistory,2024-01-02,,,Rebuilt fork,c\nreading,2025-03-02,1200,mi,,\nhistory,2025-04-02,,,Observed odometer,d\n"))
	draft, err := s.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: src}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, draft.CSVRows, 5)
	require.NotEmpty(t, draft.CSVRows[1].Problems)
	history := &repo.HistoricalServiceInput{
		Title: "Documented fork rebuild", HistoricalDate: garage.HistoricalDate{Precision: scheduleTestCost},
		ServiceCost: garage.ServiceCost{Payer: capturePriorOwner, CostKind: scheduleTestCost},
		Confidence:  captureReportedConfidence, Provenance: "other",
	}
	bad := captureObservation("2025-06-15", "3000")
	in := CaptureConfirmation{RequestKey: "confirm-batch", Reviewed: true, Decisions: []CaptureDecision{
		{Row: 2, Reading: captureObservation("2025-07-20", "1700")},
		{Row: 3, Reading: bad},
		{Row: 4, History: history},
		{Row: 5, History: history},
		{Row: 6, Reading: captureObservation("2025-04-02", "1400")},
	}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.Error(t, err)
	require.Equal(t, 1, f.client.UsageReading.Query().CountX(ctx))
	require.Zero(t, f.client.HistoricalEvent.Query().CountX(ctx))
	bad.RawValue = "1500"
	accepted, err := s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 5, accepted.Count)
	replaying, err := s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, accepted, replaying)
	require.Equal(t, 4, f.client.UsageReading.Query().CountX(ctx))
	require.Equal(t, 2, f.client.HistoricalEvent.Query().CountX(ctx))
	require.Equal(t, 6, f.client.CaptureSource.Query().CountX(ctx))

	again, err := s.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: src}, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, again.CSVRows[0].Problems, "This source matches another imported or selected row")
	// The same source row cannot be saved again under its originally parsed
	// kind, even when a reviewed decision corrected it.
	for _, decision := range []CaptureDecision{{Row: 5, Reading: captureObservation("2025-03-02", "1200")}, {Row: 6, History: history}} {
		_, err = s.ConfirmCapture(ctx, item.ID, again.ID, CaptureConfirmation{
			RequestKey: uuid.NewString(), Reviewed: true, Decisions: []CaptureDecision{decision},
		}, usageTestNow)
		require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	}
	changed := captureAttachmentFixture(t, f, ctx, item, "reissued.csv", []byte(
		"kind,date,value,unit,title,source_id\nreading,2025-04-02,1400,mi,,d\nhistory,2025-03-02,1200,mi,,\n"))
	reissued, err := s.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: changed}, usageTestNow)
	require.NoError(t, err)
	for _, row := range reissued.CSVRows {
		require.Contains(t, row.Problems, "This source matches another imported or selected row")
	}
	_, err = s.ConfirmCapture(ctx, item.ID, reissued.ID, CaptureConfirmation{
		RequestKey: "confirm-reissued-row", Reviewed: true,
		Decisions: []CaptureDecision{{Row: 2, Reading: captureObservation("2025-04-02", "1400")}},
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	expired := usageTestNow.Add(25 * time.Hour)
	require.NoError(t, f.repos.Garage.PurgeCaptureDrafts(ctx, expired))
	require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))
	_, err = s.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: src}, usageTestNow)
	require.NoError(t, err)
}

func checkCaptureArchive(t *testing.T, f garageFixture, ctx Context) {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(ctx, "Restored capture fixture", ctx.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(ctx, ctx.GID)
	require.NoError(t, err)
	key, _, err := f.svc.Exports.buildArtifact(ctx, job.ID, ctx.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(key))
	require.NoError(t, err)
	upload := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(upload), raw, nil))
	importJob, err := f.repos.Exports.CreateImport(ctx, dst.ID, upload, int64(len(raw)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(ctx, dst.ID, ctx.UID, importJob.ID)
	result, err := f.repos.Exports.Get(ctx, dst.ID, importJob.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	got, err := f.client.CaptureSource.Query().Where(capturesource.GroupID(dst.ID)).All(ctx)
	require.NoError(t, err)
	require.Len(t, got, 10)
	require.Equal(t, 1, f.client.CaptureDraft.Query().CountX(ctx))
	for _, source := range got {
		require.NotNil(t, source.AttachmentID)
	}
}

func checkCaptureAppointment(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, meterID uuid.UUID) {
	t.Helper()
	configured := config.CaptureModel{Provider: config.WorkersAIProvider, Model: "@cf/google/gemma-4-26b-a4b-it", Vision: true}
	fake := &captureFixtureProvider{fields: []capture.Field{
		{Kind: testInvoiceSource, Value: "AP-45", Page: 1},
		{Kind: "subtotal", Value: "150.00", Page: 1},
		{Kind: "credit", Value: "-25.00", Page: 1},
		{Kind: "total", Value: "125.00", Page: 1},
		{Kind: "operation", Value: "Oil and filter change", Page: 1},
	}}
	s := f.svc.Garage
	s.capture.models[config.CaptureInvoice] = []config.CaptureModel{configured}
	s.capture.clients[configured] = fake
	keys := appointmentScheduleFixture(t, f, ctx, item.ID, false)
	booking, err := s.SaveServiceAppointment(ctx, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Oil change appointment", ScheduledDate: appointmentDay, Targets: keys, RequestKey: "book-captured-work",
	}, usageTestNow)
	require.NoError(t, err)
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 90, 80))))
	sourceID := captureAttachmentFixture(t, f, ctx, item, "fixture-receipt.png", original.Bytes())
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: sourceID, Task: config.CaptureInvoice})
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{
		CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true,
	}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, draft.Warnings)
	require.Zero(t, f.client.ServiceVisit.Query().CountX(ctx))
	line := serviceLine(scheduleOil, nil)
	line.PartsMinor, line.DiscountMinor, line.AmountMinor = new(int64(15000)), new(int64(-2500)), new(int64(12500))
	completion := &CaptureAppointmentDecision{
		ID: booking.ID, ServiceAppointmentCompletion: repo.ServiceAppointmentCompletion{
			ExpectedRevision: booking.Revision, Performed: []repo.AppointmentPerformedWork{{TargetID: uuid.New(), LineIndex: 0}},
			Visit: repo.ServiceVisitInput{
				Title: booking.Name, Date: appointmentDay, InvoiceNumber: "AP-45", Lines: []repo.ServiceLineInput{line},
				ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, Currency: "usd",
					CostKind: testServiceActual, TotalMinor: new(int64(12500))},
			},
		},
	}
	in := CaptureConfirmation{RequestKey: "accept-captured-work", Reviewed: true, Decisions: []CaptureDecision{
		{Appointment: completion}, {Reading: captureObservation(appointmentDay, "4600")},
	}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.Error(t, err)
	require.Zero(t, f.client.ServiceVisit.Query().CountX(ctx))
	require.Zero(t, f.client.UsageReading.Query().Where(usagereading.ObservedDate(appointmentDay)).CountX(ctx))
	unfinished, err := s.ServiceAppointment(ctx, item.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, booking, unfinished)

	completion.Performed[0].TargetID = booking.Targets[0].ID
	accepted, err := s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.NoError(t, err)
	replayed, err := s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, accepted, replayed)
	closed, err := s.ServiceAppointment(ctx, item.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "completed", closed.State)
	require.Equal(t, "performed", closed.Targets[0].Outcome)
	require.NotNil(t, closed.VisitID)
	visit, err := s.ServiceVisit(ctx, item.ID, *closed.VisitID)
	require.NoError(t, err)
	require.Equal(t, booking.EntryID, visit.EntryID)
	require.EqualValues(t, 12500, *visit.TotalMinor)
	require.Len(t, visit.Lines, 1)
	require.EqualValues(t, 12500, *visit.Lines[0].AmountMinor)
	require.Equal(t, &visit.Lines[0].ID, closed.Targets[0].PerformedLine)
	require.EqualValues(t, -2500, *visit.Lines[0].DiscountMinor)
	require.Equal(t, sourceID, visit.Evidence[0].AttachmentID)
	requireCaptureReading(t, f, ctx, visit, appointmentDay)
	requireCaptureScheduleUsage(t, f, ctx, item.ID, meterID, visit, scheduleOil, "fluid_exchanged", "0")
}

func checkCaptureVisit(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, meterID uuid.UUID) {
	t.Helper()
	s := f.svc.Garage
	const day = "2026-05-11"
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 96, 48))))
	sourceID := captureAttachmentFixture(t, f, ctx, item, "fixture-inspection.png", original.Bytes())
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: sourceID, Task: config.CaptureInvoice})
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{
		CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true,
	}, usageTestNow)
	require.NoError(t, err)

	reading := captureObservation("2026-05-10", "3400")
	input := repo.ServiceVisitInput{
		Title: "Captured inspection", Date: day, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines: []repo.ServiceLineInput{serviceLine(appointmentInspect, nil)},
	}
	confirmation := CaptureConfirmation{RequestKey: "capture-visit-and-reading", Reviewed: true, Decisions: []CaptureDecision{
		{Reading: reading}, {Visit: &input},
	}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, confirmation, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureReview)
	reading.At.Date = day
	input.Reading = &repo.VisitReading{ReadingID: new(uuid.New())}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, confirmation, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureReview)
	require.Zero(t, f.client.UsageReading.Query().Where(usagereading.ObservedDate(day)).CountX(ctx))
	require.Equal(t, 1, f.client.ServiceVisit.Query().CountX(ctx))

	input.Reading = nil
	result, err := s.ConfirmCapture(ctx, item.ID, draft.ID, confirmation, usageTestNow)
	require.NoError(t, err)
	replay, err := s.ConfirmCapture(ctx, item.ID, draft.ID, confirmation, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, result, replay)

	source, err := f.client.CaptureSource.Query().Where(capturesource.AttachmentID(sourceID),
		capturesource.ServiceVisitIDNotNil()).Only(ctx)
	require.NoError(t, err)
	visit, err := s.ServiceVisit(ctx, item.ID, *source.ServiceVisitID)
	require.NoError(t, err)
	requireCaptureReading(t, f, ctx, visit, day)
	requireCaptureScheduleUsage(t, f, ctx, item.ID, meterID, visit, appointmentInspect, appointmentInspection, "1200")
}

func requireCaptureReading(t *testing.T, f garageFixture, ctx Context, visit repo.ServiceVisit, day string) {
	t.Helper()
	require.NotNil(t, visit.Reading)
	saved, err := f.client.UsageReading.Query().Where(usagereading.ObservedDate(day)).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, saved.ID, visit.Reading.ID)
}

func requireCaptureScheduleUsage(t *testing.T, f garageFixture, ctx Context, itemID, meterID uuid.UUID, visit repo.ServiceVisit, operation, effect, elapsed string) {
	t.Helper()
	s := f.svc.Garage
	plan, err := s.SaveSchedulePlan(ctx, itemID, uuid.Nil, repo.SchedulePlanUpdate{
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: visit.Title, Basis: garage.ServicePlanPreventive, Enabled: true},
		RequestKey:           "capture-usage-plan-" + visit.ID.String(),
	}, usageTestNow)
	require.NoError(t, err)
	rule, err := s.SaveScheduleRule(ctx, itemID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "capture-usage-rule-" + visit.ID.String(),
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: visit.Title, Target: garage.ServiceTarget{Operation: operation, Effect: effect},
			OperationRevision: 1, Mode: string(garage.ServiceRolling), Confirmed: true,
			Limits: []repo.ScheduleLimitSettings{{Variant: catalogRepeat, MeterID: &meterID, Unit: "mi", Amount: "2000"}},
		},
	}, usageTestNow)
	require.NoError(t, err)
	status, err := s.ServiceSchedules(ctx, itemID, usageTestNow)
	require.NoError(t, err)
	for _, entry := range status.Statuses {
		if entry.RuleID == rule.ID {
			require.Equal(t, visit.Lines[0].ID, entry.BaselineID)
			require.NotNil(t, entry.Usage)
			require.Equal(t, elapsed, entry.Usage.Elapsed)
			require.NotEqual(t, "missing_service_reading", entry.Usage.Reason)
			return
		}
	}
	t.Fatal("usage-based schedule for the captured visit was not returned")
}
