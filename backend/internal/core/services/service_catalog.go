package services

import (
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type CatalogIdentityQuery struct {
	Kind   string `schema:"kind"`
	Search string `schema:"search"`
	Offset int    `schema:"offset"`
	Limit  int    `schema:"limit"`
}

func (s *GarageService) CatalogIdentities(_ Context, _ uuid.UUID, _ uuid.UUID, in CatalogIdentityQuery, _ time.Time) (catalog.IdentityPage, error) {
	if in.Kind != "" {
		if _, ok := garage.Definitions().Kind(in.Kind); !ok {
			return catalog.IdentityPage{}, catalog.ErrInput
		}
	}
	if in.Offset < 0 || in.Limit < 0 || in.Limit > catalog.MaxPage || !garage.ServiceText(in.Search, 160, false) {
		return catalog.IdentityPage{}, catalog.ErrInput
	}
	if in.Limit == 0 {
		in.Limit = 40
	}
	return s.catalog.Search(in.Kind, in.Search, in.Offset, in.Limit), nil
}

func (s *GarageService) CatalogMatches(ctx Context, itemID, _ uuid.UUID, in repo.CatalogMatchInput, _ time.Time) (repo.CatalogMatchResult, error) {
	return s.repos.Garage.CatalogMatches(ctx, ctx.GID, itemID, s.catalog, in)
}

func (s *GarageService) PreviewCatalog(ctx Context, itemID, _ uuid.UUID, in repo.CatalogAdoptionInput, now time.Time) (repo.CatalogAdoptionPreview, error) {
	if s.emergencyStop {
		return repo.CatalogAdoptionPreview{}, repo.ErrGarageEmergencyStop
	}
	if err := in.ValidateSelections(); err != nil {
		return repo.CatalogAdoptionPreview{}, err
	}
	return s.repos.Garage.PreviewCatalog(ctx, ctx.GID, itemID, catalogPlanID(in), s.catalog, in, now)
}

func (s *GarageService) AdoptCatalog(ctx Context, itemID, _ uuid.UUID, in repo.CatalogAdoptionInput, now time.Time) (ScheduleWriteResult, error) {
	if err := in.ValidateSelections(); err != nil {
		return ScheduleWriteResult{}, err
	}
	planID := catalogPlanID(in)
	payload := scheduleResourceWrite[repo.CatalogAdoptionInput]{ItemID: itemID, ParentID: planID, Input: in}
	id, err := s.usageCommand(ctx, now, "schedule_catalog_adopt", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.AdoptCatalog(ctx, tx, ctx.GID, itemID, planID, s.catalog, in, now)
	})
	return ScheduleWriteResult{ID: id}, err
}

func catalogPlanID(in repo.CatalogAdoptionInput) uuid.UUID {
	if in.PlanID == nil {
		return uuid.Nil
	}
	return *in.PlanID
}

func (s *GarageService) SaveCatalogObservation(ctx Context, itemID, roleID uuid.UUID, in repo.CatalogObservationUpdate, now time.Time) (ScheduleWriteResult, error) {
	in = in.Normalize()
	payload := scheduleResourceWrite[repo.CatalogObservationUpdate]{ItemID: itemID, ParentID: roleID, Input: in}
	id, err := s.usageCommand(ctx, now, "schedule_catalog_observe", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveCatalogObservation(ctx, tx, ctx.GID, itemID, roleID, in, now)
	})
	return ScheduleWriteResult{ID: id}, err
}
