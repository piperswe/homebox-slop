package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type (
	// CoverageItem is what the insurance and warranty overviews need of one
	// owned item. Value is the estimate if there is one, else the purchase
	// price, for the whole record. It is 0 when neither is known, which
	// ValueKnown tells from a real 0.
	CoverageItem struct {
		ID               uuid.UUID  `json:"id"`
		Name             string     `json:"name"`
		Quantity         float64    `json:"quantity"`
		Value            float64    `json:"value"`
		ValueKnown       bool       `json:"valueKnown"`
		Insured          bool       `json:"insured"`
		LifetimeWarranty bool       `json:"lifetimeWarranty"`
		WarrantyExpires  types.Date `json:"warrantyExpires"`
		// LocationID is where the item is kept, also when it is inside another item.
		LocationID  *uuid.UUID `json:"locationId,omitempty"  extensions:"x-nullable,x-omitempty"`
		ImageID     *uuid.UUID `json:"imageId,omitempty"     extensions:"x-nullable,x-omitempty"`
		ThumbnailID *uuid.UUID `json:"thumbnailId,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	CoverageReport struct {
		Items []CoverageItem `json:"items"`
		// Locations are all of the collection's, so that an item's path can be told.
		Locations []ValueLocation `json:"locations"`
	}
)

// Coverage returns every item of a collection that is neither archived nor
// sold, without a query per item.
func (r *EntityRepository) Coverage(ctx context.Context, gid uuid.UUID) (CoverageReport, error) {
	report := CoverageReport{Items: []CoverageItem{}, Locations: []ValueLocation{}}

	entities, err := r.db.Entity.Query().
		Where(
			ownedItems(gid),
		).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		WithAttachments(func(q *ent.AttachmentQuery) {
			q.Where(attachment.Primary(true), attachment.TypeEQ(attachment.TypePhoto)).WithThumbnail()
		}).
		Select(
			entity.FieldName,
			entity.FieldQuantity,
			entity.FieldPurchasePrice,
			entity.FieldEstimatedMarketValue,
			entity.FieldGaragePurchasePriceKnown,
			entity.FieldInsured,
			entity.FieldLifetimeWarranty,
			entity.FieldWarrantyExpires,
		).
		All(ctx)
	if err != nil {
		return report, err
	}

	places, err := loadPlacement(ctx, r.db, gid)
	if err != nil {
		return report, err
	}
	report.Locations, err = places.locations(ctx, r.db, gid)
	if err != nil {
		return report, err
	}

	for _, e := range entities {
		value, _ := entityValue(e)
		image, thumbnail := primaryPhoto(e)
		report.Items = append(report.Items, CoverageItem{
			ID:               e.ID,
			Name:             e.Name,
			Quantity:         e.Quantity,
			Value:            orDefault(value, 0),
			ValueKnown:       value != nil,
			Insured:          e.Insured,
			LifetimeWarranty: e.LifetimeWarranty,
			WarrantyExpires:  types.DateFromDBTime(e.WarrantyExpires),
			LocationID:       places.of(e.ID),
			ImageID:          image,
			ThumbnailID:      thumbnail,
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
	Today string `json:"today"`
	// TimeZone is where Today is, so that a page left open knows when the next day begins there.
	TimeZone   string                      `json:"timeZone"`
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
	return garageWarrantyOverview(ctx, tx.Client(), gid, now)
}
func garageWarrantyOverview(ctx context.Context, db *ent.Client, gid uuid.UUID, now time.Time) (GarageWarrantyOverview, error) {
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return GarageWarrantyOverview{}, err
	}
	local, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return GarageWarrantyOverview{}, err
	}
	out := GarageWarrantyOverview{Today: now.In(local).Format(time.DateOnly), TimeZone: g.GarageTimeZone, Warranties: []GarageWarrantyOverviewRow{}}
	rows, err := db.GarageCoverageTerm.Query().Where(garagecoverageterm.HasEntityWith(
		entity.HasGroupWith(group.ID(gid)), entity.Archived(false)),
	).WithEntity().Order(ent.Desc(garagecoverageterm.FieldCreatedAt), ent.Asc(garagecoverageterm.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	successors := coverageSuccessors(rows)
	histories := make(map[uuid.UUID]garage.UsageHistory)
	for _, row := range rows {
		item := row.Edges.Entity
		if itemLifecycle(item) != garage.Active || coverageSuccessorEffective(successors[row.ID], out.Today) {
			continue
		}
		fields := garageCoverageFields(row, item)
		status, err := garageWarrantyStatus(ctx, db, gid, item.ID, out.Today, fields, histories)
		if err != nil {
			return out, err
		}
		out.Warranties = append(out.Warranties, GarageWarrantyOverviewRow{ID: row.ID, ItemID: item.ID,
			ItemName: item.Name, Name: row.Name, Kind: row.Kind, State: status.State, ExpiresOn: status.ExpiresOn, LegacyLinked: row.LegacyLinked})
	}
	return out, nil
}
