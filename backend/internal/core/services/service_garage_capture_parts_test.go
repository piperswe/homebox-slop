package services

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageCapturePartAttribution(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			t.Run("visit", func(t *testing.T) { checkCapturedPart(t, dialect, false) })
			t.Run("booked appointment", func(t *testing.T) { checkCapturedPart(t, dialect, true) })
		})
	}
}

func checkCapturedPart(t *testing.T, dialect string, booked bool) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx, item := usageFixture(t, f)
	s := f.svc.Garage
	s.autoIncrementAssetID = true
	_, err := s.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{
		Kind: captureFixtureVehicleKind, RequestKey: "capture-part-profile",
	}, usageTestNow)
	require.NoError(t, err)

	supply := newGaragePartItem(t, f, ctx, "Capture stock supplies", 4)
	role, err := s.SaveEquipmentRole(ctx, item.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "capture-part-role"},
		Component:      testGarageBrakePad, Position: testGarageFront, Name: "Capture front brake pads",
	}, usageTestNow)
	require.NoError(t, err)
	const partName = "Part created by capture confirmation"
	partLine := serviceLine("brake_pad.replace", nil)
	partLine.RoleID = &role.ID
	partLine.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	partLine.PartActions = []repo.ServicePartAction{
		{Kind: garage.FitPart, Order: 1, NewPart: &repo.NewServicePart{Name: partName}},
		{Kind: garage.RemovePart, Order: 2, NewPart: &repo.NewServicePart{Name: "Invalid removal"}},
	}
	visit := repo.ServiceVisitInput{
		Date: appointmentDay, Title: "Confirmed capture work",
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Lines:       []repo.ServiceLineInput{partLine},
	}

	decision := CaptureDecision{Visit: &visit}
	editedVisit := &visit
	var booking repo.ServiceAppointmentView
	if booked {
		keys := appointmentScheduleFixture(t, f, ctx, item.ID, false)
		booking, err = s.SaveServiceAppointment(ctx, item.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
			Name: "Capture inventory appointment", ScheduledDate: appointmentDay, Targets: keys, RequestKey: "capture-part-booking",
		}, usageTestNow)
		require.NoError(t, err)
		visit.Lines = append([]repo.ServiceLineInput{serviceLine(scheduleOil, nil)}, visit.Lines...)
		decision = CaptureDecision{Appointment: &CaptureAppointmentDecision{
			ID: booking.ID, ServiceAppointmentCompletion: repo.ServiceAppointmentCompletion{
				Visit: visit, ExpectedRevision: booking.Revision,
				Performed: []repo.AppointmentPerformedWork{{TargetID: booking.Targets[0].ID, LineIndex: 0}},
			},
		}}
		editedVisit = &decision.Appointment.Visit
	}

	model := config.CaptureModel{Provider: config.OpenRouterCaptureProvider, Model: "openai/gpt-4.1-mini", Vision: true}
	s.capture.models[config.CaptureInvoice] = []config.CaptureModel{model}
	s.capture.clients[model] = &captureFixtureProvider{}
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 86, 42))))
	sourceID := captureAttachmentFixture(t, f, ctx, item, "capture-part-invoice.png", original.Bytes())
	preview, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{AttachmentID: sourceID, Task: config.CaptureInvoice})
	require.NoError(t, err)
	draft, err := s.RunCapture(ctx, item.ID, CaptureRun{
		CaptureSelection: preview.CaptureSelection, Provider: preview.Provider, Token: preview.Token, Consent: true,
	}, usageTestNow)
	require.NoError(t, err)
	input := CaptureConfirmation{Reviewed: true, RequestKey: "apply-captured-part", Decisions: []CaptureDecision{decision}}

	_, err = s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationInput)
	require.Zero(t, f.client.Entity.Query().Where(entity.Name(partName)).CountX(ctx))
	require.Zero(t, f.client.ServiceVisit.Query().CountX(ctx))
	require.Zero(t, f.client.GarageInstallation.Query().CountX(ctx))
	require.Zero(t, f.client.CaptureSource.Query().CountX(ctx))
	checkGarageStockBalance(t, f, ctx, supply.ID, 4)
	if booked {
		current, err := s.ServiceAppointment(ctx, item.ID, booking.ID, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, booking, current)
	}

	lineIndex := len(editedVisit.Lines) - 1
	editedVisit.Lines[lineIndex].PartActions = partLine.PartActions[:1]
	saved, err := s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.NoError(t, err)
	replayed, err := s.ConfirmCapture(ctx, item.ID, draft.ID, input, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, saved, replayed)
	checkGarageStockBalance(t, f, ctx, supply.ID, 3)

	source, err := f.client.CaptureSource.Query().Where(capturesource.AttachmentID(sourceID)).Only(ctx)
	require.NoError(t, err)
	persisted, err := s.ServiceVisit(ctx, item.ID, *source.ServiceVisitID)
	require.NoError(t, err)
	part, err := f.client.Entity.Query().Where(entity.Name(partName)).Only(ctx)
	require.NoError(t, err)
	require.Positive(t, part.AssetID)
	fits, err := s.Installations(ctx, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, fits.Installations, 1)
	require.Equal(t, &persisted.Lines[lineIndex].ID, fits.Installations[0].FitLineID)
	audit, err := f.client.GarageInstallationAction.Get(ctx, *fits.Installations[0].ActionID)
	require.NoError(t, err)
	require.Equal(t, ctx.User.Name, audit.ActorLabel)
	if booked {
		current, err := s.ServiceAppointment(ctx, item.ID, booking.ID, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, "completed", current.State)
		require.Equal(t, source.ServiceVisitID, current.VisitID)
	}
}
