package services

import (
	"bytes"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	dispositionFixtureGift  = "Fixture donated station wagon"
	dispositionFixtureOther = "Fixture retired commuter car"
	dispositionNotes        = "  Signed handover retained.  "
)

func TestGarageDispositionImportRestore(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			f := newGarageFixture(t, dialect, dsn, 0)
			ctx, placeholder := usageFixture(t, f)
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(ctx, ctx.GID, placeholder.ID, true))
			gift := dispositionVehicle(t, f, ctx, dispositionFixtureGift)
			store, reminderScope := setupReleaseReminder(t, f, ctx, gift.ID)
			allowed, err := store.CanSend(ctx, reminderScope)
			require.NoError(t, err)
			require.True(t, allowed)
			other := dispositionVehicle(t, f, ctx, dispositionFixtureOther)
			importDisposition(t, f, ctx, gift, "gift,unknown,,0")
			importDisposition(t, f, ctx, other, "other,year,2025,")
			allowed, err = store.CanSend(ctx, reminderScope)
			require.NoError(t, err)
			require.False(t, allowed)
			verifyDispositions(t, f, ctx, gift.ID, other.ID, garage.DispositionYear, "2025")
			report, err := f.svc.Garage.OwnershipCosts(ctx, other.ID, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			correction := repo.DispositionInput{DispositionFields: report.Disposition.DispositionFields, ReviewDisposition: true,
				ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "correct-disposition"}
			correction.Date, correction.Precision = "2025-09", garage.DispositionMonth
			_, err = f.svc.Garage.SaveDisposition(ctx, other.ID, correction, usageTestNow)
			require.NoError(t, err)
			f = f.restart()
			verifyDispositions(t, f, ctx, gift.ID, other.ID, garage.DispositionMonth, "2025-09")

			backup := exportReminderFixture(t, f, ctx)
			dst := newGarageFixture(t, dialect, dsn, 0)
			dc, placeholder := usageFixture(t, dst)
			require.NoError(t, dst.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, placeholder.ID, true))
			job := importReminderFixture(t, dst, dc, backup)
			require.Equal(t, "completed", job.Status, job.Error)
			dst = dst.restart()
			restoredGift := releaseFindItem(t, dst, dc, dispositionFixtureGift)
			restoredOther := releaseFindItem(t, dst, dc, dispositionFixtureOther)
			require.NotEqual(t, gift.ID, restoredGift)
			verifyDispositions(t, dst, dc, restoredGift, restoredOther, garage.DispositionMonth, "2025-09")
			require.Equal(t, 2, dst.client.CaptureSource.Query().Where(capturesource.ItemDisposition(true)).CountX(dc))
			checkDispositionClear(t, dst, dc, restoredGift)
		})
	}
}

func dispositionVehicle(t *testing.T, f garageFixture, ctx Context, name string) repo.EntityOut {
	t.Helper()
	item, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: name, Quantity: 1})
	require.NoError(t, err)
	_, err = f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: name}, usageTestNow)
	require.NoError(t, err)
	return item
}

func importDisposition(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut, sourceRow string) {
	t.Helper()
	g := f.svc.Garage
	source := captureAttachmentFixture(t, f, ctx, item, "disposition-history.csv", []byte(
		"kind,disposition_type,date_precision,date,proceeds_minor,notes,source_id,title\n"+
			"disposition,"+sourceRow+",\""+dispositionNotes+"\",disposition-original,\n"+
			"history,,,2023-01-10,,,prior-owner-service,Inspected cooling system\n"))
	draft, err := g.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: source}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, draft.CSVRows[0].Problems)
	repeated, err := g.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: source}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, draft.ID, repeated.ID)
	_, err = f.repos.Entities.UpdateByGroup(ctx, ctx.GID, repo.EntityUpdate{
		ID: item.ID, Name: item.Name, Quantity: item.Quantity, EntityTypeID: item.EntityType.ID,
		Description: "Updated inventory fixture description",
	})
	require.NoError(t, err)
	refreshed, err := g.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: source}, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, draft.ID, refreshed.ID)
	require.NotEqual(t, draft.ItemUpdatedAt, refreshed.ItemUpdatedAt)
	_, err = g.CaptureDraft(ctx, item.ID, draft.ID, usageTestNow)
	require.Error(t, err)
	draft = refreshed
	before, err := g.Vehicle(ctx, item.ID, false, true)
	require.NoError(t, err)
	require.Equal(t, garage.Active, before.Lifecycle)
	require.Zero(t, f.client.CaptureSource.Query().Where(capturesource.EntityID(item.ID)).CountX(ctx))

	row := draft.CSVRows[0]
	require.Equal(t, dispositionNotes, row.Notes)
	input := CaptureConfirmation{RequestKey: "review-" + item.Name, Reviewed: true, Decisions: []CaptureDecision{
		{Row: 2, Disposition: &repo.DispositionInput{DispositionFields: garage.DispositionFields{
			Kind: row.DispositionKind, Precision: row.DatePrecision, Date: row.Date, Notes: row.Notes},
			AmountMinor: row.ProceedsMinor, ExpectedUpdatedAt: *draft.ItemUpdatedAt, ReviewDisposition: true}},
		{Row: 3, History: &repo.HistoricalServiceInput{
			Title: "Inspected cooling system", HistoricalDate: garage.HistoricalDate{
				Precision: "day", DateFrom: "2023-01-10", DateTo: "2023-01-10"},
			ServiceCost: garage.ServiceCost{Payer: capturePriorOwner, CostKind: scheduleTestCost},
			Confidence:  captureReportedConfidence, Provenance: "service_book",
		}},
	}}
	first, err := g.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.NoError(t, err)
	replay, err := g.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, first, replay)

	again, err := g.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: source}, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, again.CSVRows[0].Problems, "This source matches another imported or selected row")
	input.RequestKey += "-duplicate"
	input.Decisions = input.Decisions[:1]
	input.Decisions[0].Disposition.ExpectedUpdatedAt = *again.ItemUpdatedAt
	_, err = g.ConfirmCapture(ctx, item.ID, again.ID, input, usageTestNow)
	require.ErrorIs(t, err, repo.ErrCaptureAlreadyUsed)
}

func verifyDispositions(t *testing.T, f garageFixture, ctx Context, giftID, otherID uuid.UUID, precision garage.DispositionPrecision, date string) {
	t.Helper()
	g := f.svc.Garage
	former, err := g.Vehicles(ctx, repo.VehicleQuery{Lifecycle: garage.Former}, false, false)
	require.NoError(t, err)
	require.Len(t, former.Vehicles, 2)
	for _, vehicle := range former.Vehicles {
		require.Equal(t, garage.Former, vehicle.Lifecycle)
		require.True(t, map[uuid.UUID]bool{giftID: true, otherID: true}[vehicle.EntityID])
	}
	active, err := g.Vehicles(ctx, repo.VehicleQuery{Lifecycle: garage.Active}, false, false)
	require.NoError(t, err)
	require.Empty(t, active.Vehicles)
	reminders, _, err := f.repos.Garage.ReminderStore(false).Page(ctx, ctx.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, reminders)
	history, err := g.ServiceHistory(ctx, giftID, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, history.Historical, 1)
	gift, err := g.OwnershipCosts(ctx, giftID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, garage.DispositionGift, gift.Disposition.Kind)
	require.Equal(t, garage.DispositionUndated, gift.Disposition.Precision)
	require.Empty(t, gift.Disposition.Date)
	require.Equal(t, dispositionNotes, gift.Disposition.Notes)
	require.NotNil(t, gift.Disposition.Proceeds)
	require.Zero(t, gift.Disposition.Proceeds.Minor)
	require.Equal(t, "0.00", gift.DispositionProceeds.Amounts[0].Amount)

	other, err := g.OwnershipCosts(ctx, otherID, repo.OwnershipFilter{Year: 2025}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, date, other.Disposition.Date)
	require.Equal(t, precision, other.Disposition.Precision)
	require.Nil(t, other.Disposition.Proceeds)
	require.Equal(t, 1, other.DispositionProceeds.MissingAmounts)
	require.Empty(t, other.SaleDate)
	filter := repo.OwnershipFilter{From: "2025-09-03", To: "2025-09-29"}
	portfolio, err := g.OwnershipCosts(ctx, uuid.Nil, filter, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, portfolio.DispositionProceeds.ExcludedByDate)
	require.Empty(t, portfolio.DispositionProceeds.Amounts)
	require.Empty(t, portfolio.Portfolio.Estimated)
	var csv bytes.Buffer
	require.NoError(t, g.OwnershipCSV(ctx, &csv, giftID, repo.OwnershipFilter{}, usageTestNow))
	require.Contains(t, csv.String(), "0.00,USD")
	require.Contains(t, csv.String(), "gift,unknown,,")
	require.Contains(t, csv.String(), dispositionNotes)
	csv.Reset()
	require.NoError(t, g.OwnershipCSV(ctx, &csv, giftID, repo.OwnershipFilter{Year: 2025}, usageTestNow))
	require.NotContains(t, csv.String(), dispositionNotes)
}

func checkDispositionClear(t *testing.T, f garageFixture, ctx Context, itemID uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	report, err := g.OwnershipCosts(ctx, itemID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	source := f.client.CaptureSource.Query().Where(capturesource.EntityID(itemID), capturesource.ItemDisposition(true)).OnlyX(ctx)
	require.NotNil(t, source.AttachmentID)
	require.NotNil(t, source.DocumentID)
	in := repo.DispositionClear{ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "clear-synthetic-gift"}
	_, err = g.ClearDisposition(ctx, itemID, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageResume)
	in.ConfirmGarageResume = true
	cleared, err := g.ClearDisposition(ctx, itemID, in, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, cleared.Disposition)
	actual, err := g.Vehicle(ctx, itemID, false, true)
	require.NoError(t, err)
	require.Equal(t, garage.Active, actual.Lifecycle)
	require.Zero(t, f.client.CaptureSource.Query().Where(capturesource.EntityID(itemID), capturesource.ItemDisposition(true)).CountX(ctx))
	require.Equal(t, 1, f.client.CaptureSource.Query().Where(capturesource.EntityID(itemID), capturesource.HistoricalEventIDNotNil()).CountX(ctx))
	_, err = f.client.GarageDocument.Get(ctx, *source.DocumentID)
	require.NoError(t, err)

	draft, err := g.PrepareCaptureCSV(ctx, itemID, CaptureCSVInput{DocumentID: source.DocumentID}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, draft.CSVRows[0].Problems)
	confirm := CaptureConfirmation{RequestKey: "reconfirm-cleared-disposition", Reviewed: true, Decisions: []CaptureDecision{
		{Row: 2, Disposition: &repo.DispositionInput{DispositionFields: report.Disposition.DispositionFields,
			AmountMinor: &report.Disposition.Proceeds.Minor, ExpectedUpdatedAt: *draft.ItemUpdatedAt, ReviewDisposition: true}},
	}}
	_, err = g.ConfirmCapture(ctx, itemID, draft.ID, confirm, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, f.client.CaptureSource.Query().Where(capturesource.EntityID(itemID), capturesource.ItemDisposition(true)).CountX(ctx))
}
