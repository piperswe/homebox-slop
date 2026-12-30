package repo

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichreservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// ErrEnrichItemUnavailable is an invalid selection whose missing item must
// be indistinguishable from one in another collection.
var ErrEnrichItemUnavailable = enrichInvalid("selection contains an unavailable item")

// SelectionCounts uses the same selection validation and skip rules as CreateBatch.
func (r *EnrichRepository) SelectionCounts(ctx context.Context, gid uuid.UUID, in EnrichBatchCreate) (int, int, error) {
	ids, err := selectionIDs(in)
	if err != nil {
		return 0, 0, err
	}
	items, err := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.IDIn(ids...)).Select(entity.FieldID, entity.FieldSoldDate, entity.FieldArchived).WithEntityType().All(ctx)
	if err != nil {
		return 0, 0, err
	}
	if len(items) != len(ids) {
		return 0, 0, ErrEnrichItemUnavailable
	}
	skipped := 0
	for _, item := range items {
		if skipReason(in.Explicit, item) != "" {
			skipped++
		}
	}
	return len(items), skipped, nil
}

// PeriodSpend includes open reservations, using the UTC periods of Reserve.
func (r *EnrichRepository) PeriodSpend(ctx context.Context, gid uuid.UUID) (int64, int64, error) {
	now := time.Now().UTC()
	since := func(start time.Time) (int64, error) {
		n, err := r.db.EnrichReservation.Query().Where(enrichreservation.GroupID(gid), enrichreservation.CreatedAtGTE(start)).Aggregate(enrichSpend).Int(ctx)
		return int64(n), err
	}
	day, err := since(now.Truncate(24 * time.Hour))
	if err != nil {
		return 0, 0, err
	}
	month, err := since(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC))
	return day, month, err
}

func enrichSpend(*sql.Selector) string {
	return "COALESCE(SUM(COALESCE(settled_micros,reserved_micros)),0)"
}

// HasVehicle checks the same current association as item history.
func (r *EnrichRepository) HasVehicle(ctx context.Context, gid, id uuid.UUID) (bool, error) {
	return r.db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.HasVehicleProfile()).Exist(ctx)
}

// Question loads the trusted stage and subject before an answer.
func (r *EnrichRepository) Question(ctx context.Context, gid, id uuid.UUID) (EnrichQuestion, error) {
	q, err := r.db.EnrichQuestion.Query().Where(enrichquestion.GroupID(gid), enrichquestion.ID(id)).WithRun().Only(ctx)
	if err != nil {
		return EnrichQuestion{}, err
	}
	return questionView(q), nil
}
