package services

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) ServiceAppointments(ctx Context, itemID, cursor uuid.UUID, limit int, now time.Time) (repo.ServiceAppointmentPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ServiceAppointmentPage{}, err
	}
	return s.repos.Garage.ServiceAppointments(ctx, ctx.GID, itemID, uuid.Nil, cursor, size, now, s.emergencyStop)
}

func (s *GarageService) ReminderStatus(ctx Context) (repo.GarageReminderStatus, error) {
	return s.repos.Garage.ReminderStore(s.emergencyStop).Status(ctx, ctx.GID)
}

func (s *GarageService) ServiceAppointment(ctx Context, itemID, id uuid.UUID, now time.Time) (repo.ServiceAppointmentView, error) {
	if id == uuid.Nil {
		return repo.ServiceAppointmentView{}, &ent.NotFoundError{}
	}
	page, err := s.repos.Garage.ServiceAppointments(ctx, ctx.GID, itemID, id, uuid.Nil, 1, now, s.emergencyStop)
	if err != nil {
		return repo.ServiceAppointmentView{}, err
	}
	return page.Items[0], nil
}

func (s *GarageService) SaveServiceAppointment(ctx Context, itemID, id uuid.UUID, in repo.ServiceAppointmentUpdate, now time.Time) (repo.ServiceAppointmentView, error) {
	in.Name, in.Notes = strings.TrimSpace(in.Name), strings.TrimSpace(in.Notes)
	id, err := s.usageCommand(ctx, now, "service_appointment_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.ServiceAppointmentUpdate
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyServiceAppointment(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	if err != nil {
		return repo.ServiceAppointmentView{}, err
	}
	return s.ServiceAppointment(ctx, itemID, id, now)
}

func (s *GarageService) CancelServiceAppointment(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) (repo.ServiceAppointmentView, error) {
	id, err := s.usageCommand(ctx, now, "service_appointment_cancel", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Revision   int
	}{itemID, id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.CancelServiceAppointment(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	if err != nil {
		return repo.ServiceAppointmentView{}, err
	}
	return s.ServiceAppointment(ctx, itemID, id, now)
}

func (s *GarageService) CompleteServiceAppointment(ctx Context, itemID, id uuid.UUID, in repo.ServiceAppointmentCompletion, preview bool, now time.Time) (repo.ServiceVisit, error) {
	in.Visit.Currency = strings.ToLower(in.Visit.Currency)
	exponent, err := s.decimalExponent(in.Visit.Currency)
	if err != nil {
		return repo.ServiceVisit{}, err
	}
	settings := repo.ServicePartSettings{Actor: installationActor(ctx), AutoIncrementAssetID: s.autoIncrementAssetID}
	if preview {
		if s.emergencyStop {
			return repo.ServiceVisit{}, repo.ErrGarageEmergencyStop
		}
		return s.repos.Garage.PreviewAppointmentCompletion(ctx, ctx.GID, itemID, id, in, exponent, settings, now)
	}
	visitID, err := s.usageCommand(ctx, now, "service_appointment_complete", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.ServiceAppointmentCompletion
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyAppointmentCompletion(ctx, tx, ctx.GID, itemID, id, in, exponent, settings, now)
	})
	if err != nil {
		return repo.ServiceVisit{}, err
	}
	return s.ServiceVisit(ctx, itemID, visitID)
}
