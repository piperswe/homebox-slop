package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// StaleValueIDs selects dated estimates on active items, oldest first.
func (r *EntityRepository) StaleValueIDs(ctx context.Context, gid uuid.UUID, before types.Date, limit int) ([]uuid.UUID, error) {
	if limit <= 0 {
		return nil, nil
	}
	return r.db.Entity.Query().Where(ownedItems(gid), entity.EstimatedMarketValueNotNil(), entity.EstimatedMarketValueDateGT(types.Date{}.Time()), entity.EstimatedMarketValueDateLT(before.Time())).Order(ent.Asc(entity.FieldEstimatedMarketValueDate, entity.FieldID)).Limit(limit).IDs(ctx)
}
