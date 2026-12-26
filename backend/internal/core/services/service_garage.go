package services

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// GarageService applies the instance-wide pause independently of collection
// visibility. Future reminders and commands enter through this service.
type GarageService struct {
	repos                *repo.AllRepos
	emergencyStop        bool
	currencies           *currencies.CurrencyRegistry
	autoIncrementAssetID bool
	catalog              *catalog.Catalog
	capture              *garageCapture
}

func (s *GarageService) Command(ctx context.Context, gid uuid.UUID, now time.Time, command repo.GarageCommand, apply func(*ent.Tx) (string, error)) (string, bool, error) {
	return s.repos.Garage.Command(ctx, gid, s.emergencyStop, now, command, apply)
}

func (s *GarageService) RemindersAllowed(ctx context.Context, gid uuid.UUID) (bool, error) {
	if s.emergencyStop {
		return false, nil
	}
	g, err := s.repos.Groups.GroupByID(ctx, gid)
	return g.Garage.Enabled && !g.Garage.RemindersPaused, err
}
