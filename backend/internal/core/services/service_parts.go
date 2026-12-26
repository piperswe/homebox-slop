package services

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) Installations(ctx Context, itemID, cursor uuid.UUID, limit int) (repo.InstallationPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.InstallationPage{}, err
	}
	return s.repos.Garage.Installations(ctx, ctx.GID, itemID, cursor, size)
}

func (s *GarageService) Components(ctx Context, itemID, cursor uuid.UUID, limit int) (repo.ComponentPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ComponentPage{}, err
	}
	return s.repos.Garage.Components(ctx, ctx.GID, itemID, cursor, size)
}

func (s *GarageService) ComponentUsage(ctx Context, part uuid.UUID, dimension garage.Dimension, measure, unit string, now time.Time) (repo.MountedUsageView, error) {
	if !garage.ServiceText(measure, 80, false) {
		return repo.MountedUsageView{}, garage.ErrInstallationInput
	}
	return s.repos.Garage.ComponentUsage(ctx, ctx.GID, part, dimension, strings.TrimSpace(measure), unit, now)
}

func (s *GarageService) ComponentWork(ctx Context, part, cursor uuid.UUID, limit int) (repo.ComponentWorkPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ComponentWorkPage{}, err
	}
	return s.repos.Garage.ComponentWork(ctx, ctx.GID, part, cursor, size)
}

func (s *GarageService) ComponentCompatibility(ctx Context, part, cursor uuid.UUID, limit int) (repo.CompatibilityPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.CompatibilityPage{}, err
	}
	return s.repos.Garage.CompatibilityHistory(ctx, ctx.GID, part, cursor, size)
}

func (s *GarageService) SaveCompatibility(ctx Context, part, id uuid.UUID, in repo.CompatibilityInput, now time.Time) (repo.CompatibilityView, error) {
	id, err := s.usageCommand(ctx, now, "component_compatibility_save", in.RequestKey, struct {
		Part, ID uuid.UUID
		Data     repo.CompatibilityInput
	}{part, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveCompatibility(ctx, tx, ctx.GID, part, id, in, now)
	})
	if err != nil {
		return repo.CompatibilityView{}, err
	}
	return s.repos.Garage.Compatibility(ctx, ctx.GID, part, id)
}

func (s *GarageService) SaveComponent(ctx Context, part uuid.UUID, in repo.ComponentInput, now time.Time) (repo.ComponentView, error) {
	_, err := s.usageCommand(ctx, now, "component_save", in.RequestKey, struct {
		Part uuid.UUID
		Data repo.ComponentInput
	}{part, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveComponent(ctx, tx, ctx.GID, part, in, now)
	})
	if err != nil {
		return repo.ComponentView{}, err
	}
	return s.repos.Garage.Component(ctx, ctx.GID, part)
}

func installationActor(ctx Context) string {
	if IsWorkloadIdentityAuth(ctx) {
		return "Workload identity"
	}
	if ctx.User != nil && strings.TrimSpace(ctx.User.Name) != "" {
		return ctx.User.Name
	}
	return "Collection member"
}

func (s *GarageService) ChangeInstallations(ctx Context, in repo.InstallationCommandInput, preview bool, now time.Time) (repo.InstallationActionView, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	actor := installationActor(ctx)
	if preview {
		if s.emergencyStop {
			return repo.InstallationActionView{}, repo.ErrGarageEmergencyStop
		}
		return s.repos.Garage.PreviewInstallation(ctx, ctx.GID, actor, in, now)
	}
	id, err := s.usageCommand(ctx, now, "installation_change", in.RequestKey, in, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyInstallation(ctx, tx, ctx.GID, actor, in, now)
	})
	if err != nil {
		return repo.InstallationActionView{}, err
	}
	return s.repos.Garage.InstallationAction(ctx, ctx.GID, id)
}
