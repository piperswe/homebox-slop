package repo

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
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
	if total == 0 {
		return EntityIDPage{IDs: []uuid.UUID{}}, nil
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

// EntityNameCounts holds both counts needed for the alphabetical rail.
type EntityNameCounts struct {
	Total  int `json:"total"`
	Before int `json:"before"`
}

// CountEntityNames applies the inventory filters once and counts how many
// matches precede the boundary under the same ordering as the item list.
func (r *EntityRepository) CountEntityNames(ctx context.Context, gid uuid.UUID, q EntityQuery) (EntityNameCounts, error) {
	boundary := q.NameBefore
	q.NameBefore = ""
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return EntityNameCounts{}, err
	}
	var counts []EntityNameCounts
	err = matches.query.Unique(false).Where(func(s *sql.Selector) {
		s.SelectExpr(sql.Expr("COUNT(*) AS total"), sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("COUNT(CASE WHEN ")
			writeNameBefore(b, s, boundary, matches.naturalIndex)
			b.WriteString(" THEN 1 END) AS before")
		}))
	}).Select().Scan(ctx, &counts)
	if err != nil {
		return EntityNameCounts{}, err
	}
	if len(counts) != 1 {
		return EntityNameCounts{}, fmt.Errorf("expected one inventory count row, got %d", len(counts))
	}
	return counts[0], nil
}

// EntityPickerItem is the compact item label used by maintenance.
type EntityPickerItem struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	AssetID string    `json:"assetId"`
	Place   string    `json:"place"`
}

// EntityPickerPage holds one page of labels and its full match count.
type EntityPickerPage = PaginationResult[EntityPickerItem]

// MaintenancePickerPage loads only the labels displayed by the picker.
func (r *EntityRepository) MaintenancePickerPage(ctx context.Context, gid uuid.UUID, q EntityQuery) (EntityPickerPage, error) {
	matches, err := r.matchingEntities(ctx, gid, q)
	if err != nil {
		return EntityPickerPage{}, err
	}
	total, err := matches.query.Count(ctx)
	if err != nil {
		return EntityPickerPage{}, err
	}
	page := EntityPickerPage{Page: q.Page, PageSize: q.PageSize, Total: total, Items: []EntityPickerItem{}}
	if calculateOffset(q.Page, q.PageSize) >= total {
		return page, nil
	}
	name := func(q *ent.EntityQuery) { q.Select(entity.FieldName) }
	rows, err := matches.ordered().Select(entity.FieldName, entity.FieldAssetID).
		WithParent(name).WithLocation(name).
		Offset(calculateOffset(q.Page, q.PageSize)).Limit(q.PageSize).All(ctx)
	if err != nil {
		return EntityPickerPage{}, err
	}
	page.Items = make([]EntityPickerItem, 0, len(rows))
	for _, row := range rows {
		place := ""
		if row.Edges.Location != nil {
			place = row.Edges.Location.Name
		}
		if place == "" && row.Edges.Parent != nil {
			place = row.Edges.Parent.Name
		}
		page.Items = append(page.Items, EntityPickerItem{ID: row.ID, Name: row.Name, AssetID: AssetID(row.AssetID).String(), Place: place})
	}
	return page, nil
}
