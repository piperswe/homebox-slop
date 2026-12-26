package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type (
	// CoverageItem is what the insurance and warranty overviews need of one
	// owned item. Value is the estimate if there is one, else the purchase
	// price, for the whole record.
	CoverageItem struct {
		ID               uuid.UUID  `json:"id"`
		Name             string     `json:"name"`
		Quantity         float64    `json:"quantity"`
		Value            float64    `json:"value"`
		Insured          bool       `json:"insured"`
		LifetimeWarranty bool       `json:"lifetimeWarranty"`
		WarrantyExpires  types.Date `json:"warrantyExpires"`
	}

	CoverageReport struct {
		Items []CoverageItem `json:"items"`
	}
)

// Coverage returns every item of a collection that is neither archived nor
// sold, in one query.
func (r *EntityRepository) Coverage(ctx context.Context, gid uuid.UUID) (CoverageReport, error) {
	report := CoverageReport{Items: []CoverageItem{}}

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Archived(false),
			entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		Select(
			entity.FieldName,
			entity.FieldQuantity,
			entity.FieldPurchasePrice,
			entity.FieldEstimatedMarketValue,
			entity.FieldInsured,
			entity.FieldLifetimeWarranty,
			entity.FieldWarrantyExpires,
			entity.FieldSoldDate,
		).
		All(ctx)
	if err != nil {
		return report, err
	}

	for _, e := range entities {
		// A year below 100 is the old way of writing "no date".
		if e.SoldDate.Year() >= 100 {
			continue
		}
		value := e.PurchasePrice
		if e.EstimatedMarketValue != nil {
			value = *e.EstimatedMarketValue
		}
		report.Items = append(report.Items, CoverageItem{
			ID:               e.ID,
			Name:             e.Name,
			Quantity:         e.Quantity,
			Value:            value,
			Insured:          e.Insured,
			LifetimeWarranty: e.LifetimeWarranty,
			WarrantyExpires:  types.DateFromDBTime(e.WarrantyExpires),
		})
	}
	return report, nil
}

type GarageWarrantyOverviewRow struct {
	ID           uuid.UUID `json:"id"`
	ItemID       uuid.UUID `json:"itemId"`
	ItemName     string    `json:"itemName"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	State        string    `json:"state"`
	ExpiresOn    string    `json:"expiresOn"`
	LegacyLinked bool      `json:"legacyLinked"`
}

type GarageWarrantyOverview struct {
	Today      string                      `json:"today"`
	Warranties []GarageWarrantyOverviewRow `json:"warranties"`
}

// GarageWarrantyOverview supplies separate structured rows for Warranties.
// The existing coverage report remains the shared item-level insurance view.
func (r *GarageRepository) GarageWarrantyOverview(ctx context.Context, gid uuid.UUID, now time.Time) (GarageWarrantyOverview, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GarageWarrantyOverview{}, err
	}
	defer func() { _ = tx.Rollback() }()
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return GarageWarrantyOverview{}, err
	}
	local, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return GarageWarrantyOverview{}, err
	}
	out := GarageWarrantyOverview{Today: now.In(local).Format(time.DateOnly), Warranties: []GarageWarrantyOverviewRow{}}
	rows, err := tx.GarageCoverageTerm.Query().Where(garagecoverageterm.HasEntityWith(
		entity.HasGroupWith(group.ID(gid)), entity.Archived(false)),
	).WithEntity().Order(ent.Desc(garagecoverageterm.FieldCreatedAt), ent.Asc(garagecoverageterm.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	successors := coverageSuccessors(rows)
	histories := make(map[uuid.UUID]garage.UsageHistory)
	for _, row := range rows {
		item := row.Edges.Entity
		if garage.ItemLifecycle(item.Archived, item.SoldDate) != garage.Active || coverageSuccessorEffective(successors[row.ID], out.Today) {
			continue
		}
		fields := garageCoverageFields(row, item)
		status, err := garageWarrantyStatus(ctx, tx.Client(), gid, item.ID, out.Today, fields, histories)
		if err != nil {
			return out, err
		}
		out.Warranties = append(out.Warranties, GarageWarrantyOverviewRow{ID: row.ID, ItemID: item.ID,
			ItemName: item.Name, Name: row.Name, Kind: row.Kind, State: status.State, ExpiresOn: status.ExpiresOn, LegacyLinked: row.LegacyLinked})
	}
	return out, nil
}
