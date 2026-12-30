package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

type captureFixtureProvider struct {
	calls  atomic.Int64
	fields []docextract.Field
	err    error
}

func (p *captureFixtureProvider) Extract(_ context.Context, _ docextract.Task, pages []docextract.Page) (json.RawMessage, error) {
	p.calls.Add(1)
	if p.err != nil {
		return nil, p.err
	}
	if p.fields != nil {
		return json.Marshal(docextract.Fields{Fields: p.fields})
	}
	return json.Marshal(docextract.Fields{Fields: []docextract.Field{
		{Kind: "odometer", Value: "2040", Page: pages[0].Number},
		{Kind: "unit", Value: "days", Page: pages[0].Number, Uncertain: true},
		{Kind: "vehicle", Value: "Other fixture vehicle", Page: pages[0].Number},
	}})
}

const (
	capturePreviousMigration  = 20261231000014
	captureMigration          = 20261231000015
	captureFixtureVehicleKind = "automobile"
	captureReportedConfidence = "reported"
	capturePriorOwner         = "previous_owner"
	captureInvoiceCategory    = "invoice"
)

func TestGarageCapturePreparationAdmission(t *testing.T) {
	s := &GarageService{capture: newGarageCapture(config.GarageCaptureConf{}, config.EmbeddingConf{}, nil)}
	tenant, principal, item := uuid.New(), uuid.New(), uuid.New()
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	active := Context{Context: parent, GID: tenant, UID: principal}
	bounded, done, err := s.capture.acquire(active)
	require.NoError(t, err)
	defer done()
	require.NoError(t, bounded.Err())
	_, _, err = s.capture.acquire(Context{Context: t.Context(), GID: tenant, UID: uuid.New()})
	require.ErrorIs(t, err, docextract.ErrBusy)

	otherCollection := Context{Context: t.Context(), GID: uuid.New(), UID: principal}
	// Each entry point must reject the busy principal before doing storage or
	// preparation work. This service deliberately has no repositories.
	_, err = s.PreviewCapture(otherCollection, item, CaptureSelection{})
	require.ErrorIs(t, err, docextract.ErrBusy)
	_, err = s.RunCapture(otherCollection, item, CaptureRun{
		CaptureSelection: CaptureSelection{Model: "fixture/capture-preparation", Pages: []int{1}},
		Provider:         config.OpenRouterCaptureProvider, Token: strings.Repeat("0", 64), Consent: true,
	}, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrBusy)
	_, err = s.PrepareCaptureCSV(otherCollection, item, CaptureCSVInput{}, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrBusy)
	_, err = s.ConfirmCapture(otherCollection, item, uuid.New(), CaptureConfirmation{
		Reviewed: true, Decisions: []CaptureDecision{{Reading: captureObservation("2025-01-01", "100")}},
	}, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrBusy)

	neighbor := Context{Context: t.Context(), GID: otherCollection.GID, UID: uuid.New()}
	_, releaseNeighbor, err := s.capture.acquire(neighbor)
	require.NoError(t, err)
	defer releaseNeighbor()
	third := Context{Context: t.Context(), GID: uuid.New(), UID: uuid.New()}
	_, _, err = s.capture.acquire(third)
	require.ErrorIs(t, err, docextract.ErrBusy)
	cancel()
	require.ErrorIs(t, bounded.Err(), context.Canceled)
	_, _, err = s.capture.acquire(active)
	require.ErrorIs(t, err, context.Canceled)
	_, _, err = s.capture.acquire(otherCollection)
	require.ErrorIs(t, err, docextract.ErrBusy)

	done()
	_, releaseThird, err := s.capture.acquire(third)
	require.NoError(t, err)
	defer releaseThird()
	done() // An old release cannot clear a slot that has been reused.
	_, _, err = s.capture.acquire(third)
	require.ErrorIs(t, err, docextract.ErrBusy)
	releaseThird()
	releaseNeighbor()
	_, releaseAgain, err := s.capture.acquire(third)
	require.NoError(t, err)
	releaseAgain()
	require.Zero(t, s.capture.requests)
}

func TestGarageCaptureBudgetIsolation(t *testing.T) {
	budget := newGarageCapture(config.GarageCaptureConf{RequestsPerDay: 8}, config.EmbeddingConf{}, nil)
	tenantA, tenantB, tenantC := uuid.New(), uuid.New(), uuid.New()
	alex, blair, casey, drew := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	evening := time.Date(2026, 12, 26, 18, 59, 0, 0, time.FixedZone("fixture", -5*3600))
	at := func(tenant, principal uuid.UUID) error { return budget.spend(tenant, principal, evening) }

	require.ErrorIs(t, at(tenantA, uuid.Nil), docextract.ErrBusy)
	for range 2 {
		require.NoError(t, at(tenantA, alex))
		require.NoError(t, at(tenantA, blair))
	}
	require.ErrorIs(t, at(tenantB, alex), docextract.ErrBusy)
	require.ErrorIs(t, at(tenantA, casey), docextract.ErrBusy)
	require.NotContains(t, budget.principalRequests, casey)
	require.NotContains(t, budget.tenantRequests, tenantB)
	for range 2 {
		require.NoError(t, at(tenantB, casey))
		require.NoError(t, at(tenantB, drew))
	}
	require.ErrorIs(t, at(tenantC, uuid.New()), docextract.ErrBusy)
	require.Equal(t, 8, budget.requests)

	midnight := evening.Add(time.Minute)
	require.NoError(t, budget.spend(tenantC, alex, midnight))
	require.NotContains(t, budget.tenantRequests, tenantA)
	require.NotContains(t, budget.principalRequests, blair)
	// A delayed request arriving from before rollover cannot reopen the old day.
	require.NoError(t, at(tenantC, alex))
	require.ErrorIs(t, budget.spend(tenantB, alex, midnight), docextract.ErrBusy)
	require.Equal(t, 2, budget.requests)
	require.Equal(t, "2026-12-27", budget.day)
}

func TestGarageCaptureBudgetConcurrent(t *testing.T) {
	budget := newGarageCapture(config.GarageCaptureConf{}, config.EmbeddingConf{}, nil)
	tenant, principal := uuid.New(), uuid.New()
	burst := func(ids func() (uuid.UUID, uuid.UUID)) int64 {
		var accepted atomic.Int64
		var wg sync.WaitGroup
		for range 120 {
			gid, uid := ids()
			wg.Go(func() {
				if budget.spend(gid, uid, usageTestNow) == nil {
					accepted.Add(1)
				}
			})
		}
		wg.Wait()
		return accepted.Load()
	}

	require.EqualValues(t, 15, burst(func() (uuid.UUID, uuid.UUID) { return tenant, principal }))
	require.EqualValues(t, 15, burst(func() (uuid.UUID, uuid.UUID) { return tenant, uuid.New() }))
	require.EqualValues(t, 30, burst(func() (uuid.UUID, uuid.UUID) { return uuid.New(), uuid.New() }))
	require.Equal(t, 60, budget.requests)
	require.Len(t, budget.tenantRequests, 31)
	require.Len(t, budget.principalRequests, 46)
}

func TestGarageCaptureBudgetChargesProviderAttempts(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx, item := usageFixture(t, f)
	s := f.svc.Garage
	_, err := s.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{
		Kind: captureFixtureVehicleKind, RequestKey: "capture-budget-profile",
	}, usageTestNow)
	require.NoError(t, err)
	s.capture = newGarageCapture(config.GarageCaptureConf{RequestsPerDay: 4}, config.EmbeddingConf{}, nil)
	model := config.CaptureModel{Provider: config.OpenRouterCaptureProvider, Model: "openai/gpt-4.1-mini", Vision: true}
	fake := &captureFixtureProvider{err: docextract.ErrProvider}
	s.capture.models[config.CaptureOdometer] = []config.CaptureModel{model}
	s.capture.clients[model] = fake

	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 20, 20))))
	id := captureAttachmentFixture(t, f, ctx, item, "capture-budget.png", original.Bytes())
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: id, Task: config.CaptureOdometer})
	require.NoError(t, err)
	run := CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token}
	_, err = s.RunCapture(ctx, item.ID, run, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureConsent)
	require.Zero(t, fake.calls.Load())
	run.Consent = true
	_, err = s.RunCapture(ctx, item.ID, run, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrProvider)
	_, err = s.RunCapture(ctx, item.ID, run, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrBusy)
	require.EqualValues(t, 1, fake.calls.Load())

	other, otherItem := usageFixture(t, f)
	_, err = s.SaveVehicle(other, otherItem.ID, repo.VehicleUpdate{
		Kind: captureFixtureVehicleKind, RequestKey: "capture-budget-profile",
	}, usageTestNow)
	require.NoError(t, err)
	otherID := captureAttachmentFixture(t, f, other, otherItem, "capture-budget.png", original.Bytes())
	otherPreview, err := s.PreviewCapture(other, otherItem.ID, CaptureSelection{AttachmentID: otherID, Task: config.CaptureOdometer})
	require.NoError(t, err)
	fake.err = nil
	fake.fields = []docextract.Field{{Kind: "unsupported", Value: "fixture", Page: 1}}
	otherRun := CaptureRun{
		CaptureSelection: otherPreview.CaptureSelection, Provider: otherPreview.Provider,
		Token: otherPreview.Token, Consent: true,
	}
	_, err = s.RunCapture(other, otherItem.ID, otherRun, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrOutput)
	_, err = s.RunCapture(other, otherItem.ID, otherRun, usageTestNow)
	require.ErrorIs(t, err, docextract.ErrBusy)
	require.EqualValues(t, 2, fake.calls.Load())
	require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))
}

func TestGarageCaptureDatabaseParity(t *testing.T) {
	t.Run("migration", func(t *testing.T) { runCaptureParity(t, false) })
	t.Run("multiple-originals", func(t *testing.T) { runCaptureParity(t, true) })
}
func runCaptureParity(t *testing.T, multiple bool) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), capturePreviousMigration)
			ctx, item := usageFixture(t, f)
			_, err := f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{
				Kind: captureFixtureVehicleKind, RequestKey: "capture-fixture-profile",
			}, usageTestNow)
			require.NoError(t, err)
			meter, err := f.svc.Garage.SaveMeter(ctx, item.ID, uuid.Nil, repo.MeterUpdate{
				RequestKey: "capture-fixture-meter", MeterSettings: repo.MeterSettings{
					Name: "Capture odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true,
				},
			}, usageTestNow)
			require.NoError(t, err)
			checkConsentedCapture(t, f, ctx, item)
			checkCSVConfirmation(t, f, ctx, item)
			checkCaptureAppointment(t, f, ctx, item, meter.ID)
			checkCaptureVisit(t, f, ctx, item, meter.ID)
			if multiple {
				checkInvoiceMatch(t, f, ctx, item)
				checkManualHistoryEvidence(t, f, ctx, item, false)
				checkManualHistoryEvidence(t, f, ctx, item, true)
				fsys, err := migrations.Migrations(dialect)
				require.NoError(t, err)
				goose.SetBaseFS(fsys)
				require.NoError(t, goose.SetDialect(dialect))
				require.Error(t, goose.DownTo(f.client.Sql(), dialect, 20261231000039))
				// The refused downgrade still undid the migrations above it, which
				// remove entity columns. Reapply them before reading items again.
				require.NoError(t, goose.Up(f.client.Sql(), dialect))
				require.Equal(t, 11, f.client.CaptureSource.Query().CountX(ctx))
				checkCaptureArchive(t, f, ctx, 11)
			} else {
				checkCaptureArchive(t, f, ctx, 10)
				checkCaptureMigration(t, dialect, f, ctx)
			}
		})
	}
}

func TestPrepareCaptureCSVRejectsNonGarageItem(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, single := usageFixture(t, f)
			multiple, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Multiple items", Quantity: 2})
			require.NoError(t, err)
			location, err := f.repos.Entities.CreateContainer(ctx, ctx.GID, repo.EntityCreate{Name: "Workshop"})
			require.NoError(t, err)
			const csv = "kind,date,title\nhistory,2025-01-02,Documented work\n"
			for _, item := range []repo.EntityOut{multiple, location} {
				id := captureAttachmentFixture(t, f, ctx, item, "fixture-history.csv", []byte(csv))
				_, err := f.svc.Garage.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: id}, usageTestNow)
				require.ErrorIs(t, err, repo.ErrGarageIdentity)
			}
			require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))
			id := captureAttachmentFixture(t, f, ctx, single, "fixture-history.csv", []byte(csv))
			draft, err := f.svc.Garage.PrepareCaptureCSV(ctx, single.ID, CaptureCSVInput{AttachmentID: id}, usageTestNow)
			require.NoError(t, err)
			require.Len(t, draft.CSVRows, 1)
		})
	}
}

func checkCaptureMigration(t *testing.T, dialect string, f garageFixture, ctx Context) {
	t.Helper()
	db := f.client.Sql()
	fsys, err := migrations.Migrations(dialect)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(dialect))
	version, err := goose.GetDBVersion(db)
	require.NoError(t, err)
	require.GreaterOrEqual(t, version, int64(captureMigration))
	documents := f.client.GarageDocument.Query().CountX(ctx)
	issueLinks := f.client.GarageWorkDocument.Query().CountX(ctx)
	visits := f.client.ServiceVisit.Query().CountX(ctx)
	readings := f.client.UsageReading.Query().CountX(ctx)
	require.Positive(t, documents)
	require.Positive(t, issueLinks)
	require.Positive(t, visits)
	require.Positive(t, readings)
	require.NoError(t, goose.DownTo(db, dialect, capturePreviousMigration))
	_, err = f.client.CaptureSource.Query().Count(ctx)
	require.Error(t, err)
	_, err = f.client.CaptureDraft.Query().Count(ctx)
	require.Error(t, err)
	require.NoError(t, goose.UpTo(db, dialect, captureMigration))
	captureVersion, err := goose.GetDBVersion(db)
	require.NoError(t, err)
	require.EqualValues(t, captureMigration, captureVersion)
	require.Zero(t, f.client.CaptureSource.Query().CountX(ctx))
	require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))
	require.Equal(t, documents, f.client.GarageDocument.Query().CountX(ctx))
	require.Equal(t, issueLinks, f.client.GarageWorkDocument.Query().CountX(ctx))
	require.Equal(t, visits, f.client.ServiceVisit.Query().CountX(ctx))
	require.Equal(t, readings, f.client.UsageReading.Query().CountX(ctx))
	require.NoError(t, goose.Up(db, dialect))
	finalVersion, err := goose.GetDBVersion(db)
	require.NoError(t, err)
	require.Equal(t, version, finalVersion)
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
	retriedDraft, err := s.RunCapture(ctx, item.ID, request, usageTestNow)
	require.NoError(t, err)
	// Database drivers may decode an equivalent instant with a different location.
	require.True(t, draft.ExpiresAt.Equal(retriedDraft.ExpiresAt))
	retriedDraft.ExpiresAt = draft.ExpiresAt
	require.Equal(t, draft, retriedDraft)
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
		if errors.Is(failures[i], docextract.ErrBusy) {
			results[i], failures[i] = s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
		}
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
	retriedDraft, err := s.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: src}, usageTestNow)
	require.NoError(t, err)
	// Database drivers may decode an equivalent instant with a different location.
	require.True(t, draft.ExpiresAt.Equal(retriedDraft.ExpiresAt))
	retriedDraft.ExpiresAt = draft.ExpiresAt
	require.Equal(t, draft, retriedDraft)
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

func checkCaptureArchive(t *testing.T, f garageFixture, ctx Context, sources int) {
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
	require.Len(t, got, sources)
	require.Equal(t, 1, f.client.CaptureDraft.Query().CountX(ctx))
	dest := ctx
	dest.GID = dst.ID
	var restoredIssueEvidence bool
	for _, source := range got {
		require.NotNil(t, source.AttachmentID)
		require.NotNil(t, source.DocumentID)
		doc, err := f.client.GarageDocument.Get(ctx, *source.DocumentID)
		require.NoError(t, err)
		require.Equal(t, source.EntityID, doc.EntityID)
		require.Equal(t, *source.AttachmentID, doc.AttachmentID)
		if doc.Title == "Inspection invoice" && source.ServiceVisitID != nil {
			issues, err := f.svc.Garage.Issues(dest, source.EntityID, "", 10, true)
			require.NoError(t, err)
			require.Len(t, issues.Issues, 1)
			issue, err := f.svc.Garage.IssueHistory(dest, source.EntityID, issues.Issues[0].ID, nil, uuid.Nil, 10)
			require.NoError(t, err)
			require.Len(t, issue.Documents, 1)
			require.Equal(t, doc.ID, issue.Documents[0].DocumentID)
			require.Equal(t, doc.AttachmentID, issue.Documents[0].AttachmentID)
			require.NotEqual(t, doc.EntityID, issue.Documents[0].OriginalItemID)
			restoredIssueEvidence = true
		}
	}
	require.True(t, restoredIssueEvidence)
}

func checkCaptureAppointment(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, meterID uuid.UUID) {
	t.Helper()
	configured := config.CaptureModel{Provider: config.WorkersAIProvider, Model: "@cf/google/gemma-4-26b-a4b-it", Vision: true}
	fake := &captureFixtureProvider{fields: []docextract.Field{
		{Kind: config.CaptureInvoice, Value: "AP-45", Page: 1},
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
				ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, Currency: "CAD",
					CostKind: testServiceActual, TotalMinor: new(int64(12500)),
					Converted: &garage.CostAmount{Currency: "USD", Exponent: 2, Minor: 12_000}, ConversionSource: "Card statement"},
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
	require.Equal(t, "cad", visit.Currency)
	require.NotNil(t, visit.Converted)
	require.Equal(t, garage.CostAmount{Currency: "usd", Exponent: 2, Minor: 12_000}, *visit.Converted)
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
	owner, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Invoice storage item", Quantity: 1, EntityTypeID: item.EntityType.ID})
	require.NoError(t, err)
	sourceID := captureAttachmentFixture(t, f, ctx, owner, "fixture-inspection.png", original.Bytes())
	selection := CaptureSelection{AttachmentID: sourceID, Task: config.CaptureInvoice}
	_, err = s.PreviewCapture(ctx, item.ID, selection)
	require.Error(t, err)
	record, err := s.SaveGarageDocument(ctx, item.ID, uuid.Nil, repo.GarageDocumentUpdate{
		ServiceCommand:       repo.ServiceCommand{RequestKey: "capture-index-inspection"},
		GarageDocumentFields: repo.GarageDocumentFields{AttachmentID: sourceID, Title: "Inspection invoice", Category: captureInvoiceCategory},
	}, usageTestNow)
	require.NoError(t, err)
	selection.DocumentID = &record.ID
	_, err = s.PreviewCapture(ctx, owner.ID, selection)
	require.Error(t, err)
	preview, err := s.PreviewCapture(ctx, item.ID, selection)
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{
		CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true,
	}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, owner.ID, draft.OriginalItemID)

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
	require.Equal(t, &record.ID, source.DocumentID)
	visit, err := s.ServiceVisit(ctx, item.ID, *source.ServiceVisitID)
	require.NoError(t, err)
	require.Len(t, visit.Evidence, 1)
	require.Equal(t, &owner.ID, visit.Evidence[0].ItemID)
	docs, err := s.GarageDocuments(ctx, item.ID, uuid.Nil, captureInvoiceCategory, "Inspection invoice", 30)
	require.NoError(t, err)
	require.Len(t, docs.Documents, 1)
	require.Len(t, docs.Documents[0].Links, 1)
	require.Equal(t, visit.ID, docs.Documents[0].Links[0].TargetID)
	issue, _ := seedFailedIssueInspection(t, f, ctx, item.ID)
	_, err = s.LinkWorkDocument(ctx, item.ID, issue, repo.WorkDocumentIssue, repo.WorkDocumentInput{
		IssueRequest: repo.IssueRequest{RequestKey: "capture-inspection-issue-evidence"}, DocumentID: record.ID,
	}, usageTestNow)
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

func TestGarageReviewedCaptureHistoricalReading(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, former := range []bool{true, false} {
				sc, item := usageFixture(t, f)
				g := f.svc.Garage
				_, err := g.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: captureFixtureVehicleKind, RequestKey: "historical-capture-profile"}, usageTestNow)
				require.NoError(t, err)
				meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "historical-capture-meter",
					MeterSettings: repo.MeterSettings{Name: "History odometer", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", Primary: true},
				}, usageTestNow)
				require.NoError(t, err)
				if former {
					current, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, item.ID)
					require.NoError(t, err)
					_, err = g.SaveDisposition(sc, item.ID, repo.DispositionInput{
						DispositionFields: garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionDay, Date: "2026-01-15"},
						ExpectedUpdatedAt: current.UpdatedAt, RequestKey: "historical-capture-disposition", ReviewDisposition: true,
					}, usageTestNow)
					require.NoError(t, err)
				} else {
					require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
				}
				model := config.CaptureModel{Provider: config.OpenRouterCaptureProvider, Model: "fixture/history", Vision: true}
				g.capture.models[config.CaptureOdometer] = []config.CaptureModel{model}
				g.capture.clients[model] = &captureFixtureProvider{}
				var content bytes.Buffer
				require.NoError(t, png.Encode(&content, image.NewRGBA(image.Rect(0, 0, 80, 40))))
				id := captureAttachmentFixture(t, f, sc, item, "historical-dashboard.png", content.Bytes())
				preview, err := g.PreviewCapture(sc, item.ID, CaptureSelection{AttachmentID: id, Task: config.CaptureOdometer})
				require.NoError(t, err)
				draft, err := g.RunCapture(sc, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Token: preview.Token, Provider: preview.Provider, Consent: true}, usageTestNow)
				require.NoError(t, err)
				input := CaptureConfirmation{Reviewed: true, RequestKey: "historical-capture-confirm", Decisions: []CaptureDecision{
					{Reading: captureObservation("2025-12-20", "2040")},
				}}
				if former {
					bad := input
					bad.Decisions = []CaptureDecision{{Reading: captureObservation("2026-02-20", "2040")}}
					_, err = g.ConfirmCapture(sc, item.ID, draft.ID, bad, usageTestNow)
					require.ErrorIs(t, err, garage.ErrUsageInput)
				}
				_, err = g.ConfirmCapture(sc, item.ID, draft.ID, input, usageTestNow)
				require.NoError(t, err)
				history, err := g.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 10, usageTestNow)
				require.NoError(t, err)
				require.Len(t, history.Readings, 1)
				require.Equal(t, "capture", history.Readings[0].Source)
			}
		})
	}
}

// A08/US27: a new scan may add evidence, never another visit or charge.
func checkInvoiceMatch(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	s := f.svc.Garage
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 130, 85))))
	file := captureAttachmentFixture(t, f, ctx, item, "second-scan.png", buf.Bytes())
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: file, Task: config.CaptureInvoice})
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true}, usageTestNow)
	require.NoError(t, err)
	query := InvoiceSearch{Number: " AP-45 ", Provider: "Unknown shop"}
	list, err := s.CaptureMatches(ctx, item.ID, draft.ID, query, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, list.Total)
	require.Len(t, list.Candidates, 1)
	before, err := s.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	prior := list.Candidates[0]
	require.False(t, prior.Linked)
	require.Equal(t, "cad", prior.Currency)
	other := ctx
	other.GID = uuid.New()
	_, err = s.CaptureMatches(other, item.ID, draft.ID, query, usageTestNow)
	require.Error(t, err)
	history := CaptureConfirmation{Reviewed: true, RequestKey: "history-no-match", Decisions: []CaptureDecision{{History: &repo.HistoricalServiceInput{}}}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, history, usageTestNow)
	require.ErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	history.ReviewedNumber = &query.Number
	history.Rejected = []repo.InvoiceRejection{{ID: prior.ID, Revision: prior.Revision + 1}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, history, usageTestNow)
	require.ErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	fresh := CaptureConfirmation{Reviewed: true, RequestKey: "stale-no-match", Decisions: []CaptureDecision{{Visit: &repo.ServiceVisitInput{InvoiceNumber: "AP-45"}}}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, fresh, usageTestNow)
	require.ErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	fresh.Rejected = []repo.InvoiceRejection{{ID: prior.ID, Revision: prior.Revision + 1}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, fresh, usageTestNow)
	require.ErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	fresh.Rejected[0].Revision = prior.Revision
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, fresh, usageTestNow)
	require.Error(t, err) // intentionally incomplete visit reached its own validation
	require.NotErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	require.EqualValues(t, 12500, *prior.Amount)
	blank, err := s.CaptureMatches(ctx, item.ID, draft.ID, InvoiceSearch{}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, blank.Candidates)
	_, err = s.CaptureMatches(ctx, uuid.New(), draft.ID, query, usageTestNow)
	require.Error(t, err)
	visits := f.client.ServiceVisit.Query().CountX(ctx)
	spend := f.client.GarageExpense.Query().CountX(ctx)
	in := CaptureConfirmation{Reviewed: true, RequestKey: "reuse-scan", Reuse: &InvoiceReuse{VisitID: prior.ID, AttachmentID: file, Revision: prior.Revision + 1, Number: " ap-45 "}}
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrInvoiceMatchesChanged)
	in.Reuse.Revision = prior.Revision
	concurrent := in
	concurrent.RequestKey = "competing-scan"
	type result struct {
		accepted CaptureAcceptance
		err      error
		command  CaptureConfirmation
	}
	replies := make(chan result, 2)
	for _, command := range []CaptureConfirmation{in, concurrent} {
		go func() {
			accepted, e := s.ConfirmCapture(ctx, item.ID, draft.ID, command, usageTestNow)
			replies <- result{accepted, e, command}
		}()
	}
	winner, loser := <-replies, <-replies
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.Error(t, loser.err)
	replay, err := s.ConfirmCapture(ctx, item.ID, draft.ID, winner.command, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, winner.accepted, replay)
	require.Equal(t, visits, f.client.ServiceVisit.Query().CountX(ctx))
	require.Equal(t, spend, f.client.GarageExpense.Query().CountX(ctx))
	visit, err := s.ServiceVisit(ctx, item.ID, prior.ID)
	require.NoError(t, err)
	require.Len(t, visit.Evidence, 2)
	preview, err = s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: file, Task: config.CaptureInvoice})
	require.NoError(t, err)
	again, err := s.RunCapture(ctx, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true}, usageTestNow)
	require.NoError(t, err)
	fresh.Decisions[0].Visit.InvoiceNumber = ""
	fresh.Rejected = nil
	_, err = s.ConfirmCapture(ctx, item.ID, again.ID, fresh, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	_, err = s.ConfirmCapture(ctx, item.ID, again.ID, history, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	require.NoError(t, s.DismissCaptureDraft(ctx, item.ID, again.ID))
	copyID := captureAttachmentFixture(t, f, ctx, item, "copy.png", buf.Bytes())
	require.NotEqual(t, file, copyID)
	preview, err = s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: copyID, Task: config.CaptureInvoice})
	require.NoError(t, err)
	copied, err := s.RunCapture(ctx, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true}, usageTestNow)
	require.NoError(t, err)
	_, err = s.ConfirmCapture(ctx, item.ID, copied.ID, fresh, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	require.NoError(t, s.DismissCaptureDraft(ctx, item.ID, copied.ID))
	after, err := s.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, before.Totals, after.Totals)
	require.EqualValues(t, 12500, *visit.TotalMinor)
	_, err = s.CaptureDraft(ctx, item.ID, draft.ID, usageTestNow)
	require.True(t, ent.IsNotFound(err))
}

func checkManualHistoryEvidence(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, expense bool) {
	t.Helper()
	s := f.svc.Garage
	var buf bytes.Buffer
	width := 126
	if expense {
		width++
	}
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 87))))
	file := captureAttachmentFixture(t, f, ctx, item, "paid.png", buf.Bytes())
	if expense {
		_, err := s.SaveGarageExpense(ctx, item.ID, uuid.Nil, repo.GarageExpenseInput{Date: "2021-04-15", Category: garage.CostRepair, Kind: garage.ExpenseCharge, AmountMinor: new(int64(18450)), Title: "Repair receipt", AttachmentID: &file, RequestKey: "manual-repair-expense"}, usageTestNow)
		require.NoError(t, err)
	} else {
		original, err := s.SaveGarageDocument(ctx, item.ID, uuid.Nil, repo.GarageDocumentUpdate{
			ServiceCommand: repo.ServiceCommand{RequestKey: "manual-index"}, GarageDocumentFields: repo.GarageDocumentFields{AttachmentID: file, Title: "Paid", Category: captureInvoiceCategory}}, usageTestNow)
		require.NoError(t, err)
		event, err := s.SaveHistoricalService(ctx, item.ID, uuid.Nil, repo.HistoricalServiceInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: "paid-repair"}, Title: "Paid repair",
			HistoricalDate: garage.HistoricalDate{Precision: "year", DateFrom: "2021-01-01", DateTo: "2021-12-31"},
			Confidence:     captureReportedConfidence, Provenance: testInvoiceSource,
			ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(18450))},
		}, usageTestNow)
		require.NoError(t, err)
		_, err = s.LinkGarageDocument(ctx, item.ID, original.ID, repo.GarageDocumentLinkUpdate{RequestKey: "paid-link", Target: repo.GarageDocumentTarget{Kind: "historical_event", ID: event.ID, ExpectedRevision: event.Revision}}, usageTestNow)
		require.NoError(t, err)
	}
	before, err := s.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: file, Task: config.CaptureInvoice})
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true}, usageTestNow)
	require.NoError(t, err)
	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, CaptureConfirmation{Reviewed: true, RequestKey: "duplicate-repair", Decisions: []CaptureDecision{{Visit: &repo.ServiceVisitInput{InvoiceNumber: "manual"}}}}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
	after, err := s.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, before.Totals, after.Totals)
	require.NoError(t, s.DismissCaptureDraft(ctx, item.ID, draft.ID))
}

func TestDecisionBudgetAtomic(t *testing.T) {
	b := newInferenceBudget(60)
	tenant, user := uuid.New(), uuid.New()
	now := time.Now()
	require.NoError(t, b.reserve(tenant, user, now, 8))
	require.ErrorIs(t, b.reserve(tenant, user, now, 8), docextract.ErrBusy)
	require.ErrorIs(t, b.reserve(tenant, user, now, 16), ErrDecisionCapacity)
	require.Equal(t, 8, b.requests)
	require.NoError(t, b.reserve(tenant, user, now, 7))
}
