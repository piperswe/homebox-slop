package services

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (s *GarageService) SearchServiceProviders(ctx Context, search string, includeRetired bool, offset, limit int) (repo.ServiceProviderPage, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.ServiceProviderPage{}, err
	}
	if offset < 0 || offset > 1_000_000 || len(search) > 500 {
		return repo.ServiceProviderPage{}, garage.ErrServiceInput
	}
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ServiceProviderPage{}, err
	}
	return s.repos.Garage.SearchServiceProviders(ctx, ctx.GID, search, includeRetired, offset, size)
}

func (s *GarageService) ServiceProvider(ctx Context, id uuid.UUID) (repo.ServiceProvider, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.ServiceProvider{}, err
	}
	return s.repos.Garage.ServiceProvider(ctx, ctx.GID, id)
}

func (s *GarageService) SaveProviderPatch(ctx Context, id uuid.UUID, in repo.ProviderPatch, now time.Time) (repo.ServiceProvider, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.ServiceProvider{}, err
	}
	id, err := s.usageCommand(ctx, now, "service_provider_patch", in.RequestKey, struct {
		ID     uuid.UUID
		Update repo.ProviderPatch
	}{id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveProviderPatch(ctx, tx, ctx.GID, id, in)
	})
	if err != nil {
		return repo.ServiceProvider{}, err
	}
	return s.ServiceProvider(ctx, id)
}

func (s *GarageService) SetServiceProvider(ctx Context, itemID, id uuid.UUID, kind string, in repo.ServiceProviderLink, now time.Time) (any, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return nil, err
	}
	if itemID == uuid.Nil || id == uuid.Nil || in.ExpectedRevision < 1 {
		return nil, garage.ErrServiceInput
	}
	var apply func(*ent.Tx) (uuid.UUID, error)
	switch kind {
	case "visit":
		apply = func(tx *ent.Tx) (uuid.UUID, error) {
			return s.repos.Garage.SetServiceVisitProvider(ctx, tx, ctx.GID, itemID, id, in)
		}
	case "historical":
		apply = func(tx *ent.Tx) (uuid.UUID, error) {
			return s.repos.Garage.SetHistoricalServiceProvider(ctx, tx, ctx.GID, itemID, id, in)
		}
	default:
		return nil, fmt.Errorf("%w: select visit or historical", garage.ErrServiceInput)
	}
	_, err := s.usageCommand(ctx, now, "service_provider_link", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Kind       string
		Update     repo.ServiceProviderLink
	}{itemID, id, kind, in}, apply)
	if err != nil {
		return nil, err
	}
	if kind == "visit" {
		return s.ServiceVisit(ctx, itemID, id)
	}
	return s.HistoricalService(ctx, itemID, id)
}
