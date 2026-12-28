package services

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) TireSets(ctx Context, item, cursor uuid.UUID, limit int, now time.Time) (repo.TireSetsPage, error) {
	return s.TireSetsAt(ctx, item, cursor, limit, now, nil)
}

// TireSetsAt reads wheel positions at an optional installation boundary.
func (s *GarageService) TireSetsAt(ctx Context, item, cursor uuid.UUID, limit int, now time.Time, point *garage.UsagePoint) (repo.TireSetsPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.TireSetsPage{}, err
	}
	return s.repos.Garage.TireSets(ctx, ctx.GID, item, cursor, size, now, s.emergencyStop, point)
}

func (s *GarageService) WheelItem(ctx Context, item uuid.UUID) (*repo.WheelItemView, error) {
	return s.repos.Garage.WheelItem(ctx, ctx.GID, item)
}

func (s *GarageService) SaveWheelItem(ctx Context, item uuid.UUID, in repo.WheelItemInput, now time.Time) (*repo.WheelItemView, error) {
	_, err := s.usageCommand(ctx, now, "wheel_item_save", in.RequestKey, struct {
		Item uuid.UUID
		Data repo.WheelItemInput
	}{item, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveWheelItem(ctx, tx, ctx.GID, item, in, now)
	})
	if err != nil {
		return nil, err
	}
	return s.WheelItem(ctx, item)
}

func (s *GarageService) WheelMeasurements(ctx Context, item, cursor uuid.UUID, limit int) (repo.WheelMeasurementPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.WheelMeasurementPage{}, err
	}
	return s.repos.Garage.WheelMeasurements(ctx, ctx.GID, item, cursor, size)
}

func (s *GarageService) SaveWheelMeasurement(ctx Context, item, id uuid.UUID, in repo.WheelMeasurementInput, now time.Time) (repo.WheelMeasurementView, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	id, err := s.usageCommand(ctx, now, "wheel_measurement_save", in.RequestKey, struct {
		Item, ID uuid.UUID
		Data     repo.WheelMeasurementInput
	}{item, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveWheelMeasurement(ctx, tx, ctx.GID, item, id, installationActor(ctx), in, now)
	})
	if err != nil {
		return repo.WheelMeasurementView{}, err
	}
	return s.repos.Garage.WheelMeasurement(ctx, ctx.GID, item, id)
}

func (s *GarageService) ChangeWheelFitment(ctx Context, in repo.WheelFitmentInput, preview bool, now time.Time) (repo.WheelFitmentView, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	actor := installationActor(ctx)
	if preview {
		if s.emergencyStop {
			return repo.WheelFitmentView{}, repo.ErrGarageEmergencyStop
		}
		return s.repos.Garage.PreviewWheelFitment(ctx, ctx.GID, actor, in, now)
	}
	applied := false
	id, err := s.usageCommand(ctx, now, "wheel_fitment_change", in.RequestKey, in, func(tx *ent.Tx) (uuid.UUID, error) {
		applied = true
		return s.repos.Garage.ApplyWheelFitment(ctx, tx, ctx.GID, actor, in, now)
	})
	if err != nil {
		return repo.WheelFitmentView{}, err
	}
	return s.repos.Garage.WheelFitment(ctx, ctx.GID, id, !applied)
}
