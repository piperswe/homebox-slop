package repo

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
)

// EntitySelection is a snapshot for bulk confirmations, never authorization
// to mutate. Writes still check access to each selected ID.
type EntitySelection struct {
	ID         uuid.UUID `json:"id"`
	Archived   bool      `json:"archived"`
	IsLocation bool      `json:"isLocation" sql:"is_location"`
}

// EntityIDPage contains a bounded page of matching IDs and the full match count.
type EntityIDPage struct {
	IDs   []uuid.UUID `json:"ids"`
	Total int         `json:"total"`
}

// EntityIDs omits the edges, ownership calculations and summary mapping.
func (r *EntityRepository) EntityIDs(ctx context.Context, gid uuid.UUID, q EntityQuery) (EntityIDPage, error) {
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return EntityIDPage{}, err
	}
	total, err := matches.query.Count(ctx)
	if err != nil {
		return EntityIDPage{}, err
	}
	ids, err := matches.ordered().Unique(false).Offset(calculateOffset(q.Page, q.PageSize)).Limit(q.PageSize).IDs(ctx)
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return EntityIDPage{IDs: ids, Total: total}, err
}

// SelectMatching resolves the filter once, so later changes cannot silently
// add new matches to a confirmed action. No descriptions or media are loaded.
func (r *EntityRepository) SelectMatching(ctx context.Context, gid uuid.UUID, q EntityQuery, excluded []uuid.UUID) ([]EntitySelection, error) {
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return nil, err
	}
	qb := matches.ordered()
	if len(excluded) > 0 {
		qb.Where(entity.IDNotIn(excluded...))
	}
	var rows []EntitySelection
	err = qb.Unique(false).Select(entity.FieldID, entity.FieldArchived).Aggregate(func(s *sql.Selector) string {
		types := sql.Table(entitytype.Table)
		s.LeftJoin(types).On(s.C(entity.EntityTypeColumn), types.C(entitytype.FieldID))
		return "COALESCE(" + types.C(entitytype.FieldIsLocation) + ", FALSE) AS is_location"
	}).Scan(ctx, &rows)
	if rows == nil {
		rows = []EntitySelection{}
	}
	return rows, err
}
