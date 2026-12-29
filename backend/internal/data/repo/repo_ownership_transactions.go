package repo

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type OwnershipValuationInput struct {
	ServiceCommand
	Date        string `json:"date"`
	AmountMinor int64  `json:"amountMinor"`
	Source      string `json:"source"`
}

type OwnershipTransactionInput struct {
	Date               string                 `json:"date"`
	AmountMinor        *int64                 `json:"amountMinor,omitempty"        extensions:"x-nullable,x-omitempty"`
	KeepAmount         bool                   `json:"keepAmount,omitempty"         extensions:"x-nullable,x-omitempty"`
	ExpectedUpdatedAt  time.Time              `json:"expectedUpdatedAt"`
	RequestKey         string                 `json:"requestKey"`
	ReviewSale         bool                   `json:"reviewSale"`
	GarageSaleIncludes []RetainedInstallation `json:"garageSaleIncludes,omitempty" extensions:"x-nullable,x-omitempty"`
	GarageSaleKeeps    []RetainedComponent    `json:"garageSaleKeeps,omitempty"    extensions:"x-nullable,x-omitempty"`
}

type GarageSaleChecklist struct {
	ItemID             uuid.UUID `json:"itemId"`
	UpdatedAt          time.Time `json:"updatedAt"`
	PendingMaintenance int       `json:"pendingMaintenance"`
	OpenIssues         int       `json:"openIssues"`
	RetainedParts      int       `json:"retainedParts"`
	// Sold retains the legacy exact-date sale indicator.
	Sold     bool `json:"sold"`
	Disposed bool `json:"disposed"`
}

func (r *GarageRepository) SaleChecklist(ctx context.Context, gid, itemID uuid.UUID, now time.Time) (GarageSaleChecklist, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GarageSaleChecklist{}, err
	}
	defer func() { _ = tx.Rollback() }()
	return readSaleChecklist(ctx, tx.Client(), gid, itemID, now)
}

func readSaleChecklist(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, now time.Time) (GarageSaleChecklist, error) {
	item, err := vehicleItem(ctx, db, gid, itemID)
	if err != nil {
		return GarageSaleChecklist{}, err
	}
	if item.Edges.VehicleProfile == nil {
		return GarageSaleChecklist{}, ErrGarageIdentity
	}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return GarageSaleChecklist{}, err
	}
	pending, err := db.MaintenanceEntry.Query().Where(maintenanceentry.EntityID(itemID),
		withoutAppointment(serviceappointment.StateCancelled),
		scheduledMaintenance(types.DateFromString(today).Time())).Count(ctx)
	if err != nil {
		return GarageSaleChecklist{}, err
	}
	issues, err := issuesForItem(db, gid, itemID).Where(garageissue.StateNEQ(string(garage.IssueResolved))).Count(ctx)
	if err != nil {
		return GarageSaleChecklist{}, err
	}
	day := today
	if saleDay := ownershipSaleDay(item); saleDay != "" {
		day = saleDay
	}
	parts, err := retainedOwnershipParts(ctx, db, gid, itemID, day, false)
	return GarageSaleChecklist{ItemID: itemID, UpdatedAt: item.UpdatedAt, PendingMaintenance: pending,
		OpenIssues: issues, RetainedParts: len(parts), Sold: garage.HasInventoryDate(item.SoldDate),
		Disposed: dispositionFields(item) != nil}, err
}

func (r *GarageRepository) ApplyOwnershipTransaction(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID,
	in OwnershipTransactionInput, sale bool, exponent int, now time.Time) (uuid.UUID, error) {
	db := tx.Client()
	item, err := vehicleItem(ctx, db, gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if item.Edges.VehicleProfile == nil {
		return uuid.Nil, ErrGarageIdentity
	}
	if in.ExpectedUpdatedAt.IsZero() || !item.UpdatedAt.Equal(in.ExpectedUpdatedAt) {
		return uuid.Nil, ErrServiceRevision
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return uuid.Nil, err
	}
	if !garage.ValidServiceDay(in.Date) || in.Date > today {
		return uuid.Nil, fmt.Errorf("%w: enter a completed ownership transaction date", garage.ErrOwnershipCost)
	}
	price := float64(0)
	if in.AmountMinor != nil {
		amount := garage.CostAmount{Minor: *in.AmountMinor, Exponent: exponent, Currency: collection.Currency}
		if err := amount.Validate(); err != nil {
			return uuid.Nil, err
		}
		price = float64(amount.Minor) / math.Pow10(exponent)
	}
	if in.KeepAmount && !sale {
		return uuid.Nil, fmt.Errorf("%w: only a sale can keep its recorded amount", garage.ErrOwnershipCost)
	}
	day := types.DateFromString(in.Date).Time()
	update := tx.Entity.UpdateOneID(itemID)
	if sale {
		price, known, err := salePrice(item, in.AmountMinor, in.KeepAmount, collection.Currency, exponent)
		if err != nil {
			return uuid.Nil, err
		}
		if item.GarageDispositionKind != "" && (item.GarageDispositionKind != string(garage.DispositionSale) || item.GarageDispositionPrecision != string(garage.DispositionDay)) {
			return uuid.Nil, ErrDispositionConflict
		}
		if !in.ReviewSale || garage.HasInventoryDate(item.PurchaseDate) && day.Before(item.PurchaseDate) {
			return uuid.Nil, fmt.Errorf("%w: review the sale checklist and choose a date on or after acquisition", garage.ErrOwnershipCost)
		}
		if err := checkPartsSale(ctx, db, gid, itemID, day, in.GarageSaleIncludes, in.GarageSaleKeeps); err != nil {
			return uuid.Nil, err
		}
		if err := disconnectCables(ctx, db, gid, itemID, nil); err != nil {
			return uuid.Nil, err
		}
		update.SetSoldDate(day).SetSoldPrice(price).SetGarageSalePriceKnown(known)
		if item.GarageDispositionKind != "" {
			update.SetGarageDispositionDate(in.Date)
		}
	} else {
		if dispositionLastDay(item) != "" && in.Date > dispositionLastDay(item) {
			return uuid.Nil, fmt.Errorf("%w: purchase date follows the sale date", garage.ErrOwnershipCost)
		}
		update.SetPurchaseDate(day).SetPurchasePrice(price).SetGaragePurchasePriceKnown(in.AmountMinor != nil)
	}
	return itemID, update.Exec(ctx)
}

func (r *GarageRepository) ApplyOwnershipValuation(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID,
	in OwnershipValuationInput, exponent int, now time.Time) (uuid.UUID, error) {
	db := tx.Client()
	item, err := serviceItem(ctx, db, gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return uuid.Nil, err
	}
	if !garage.ValidServiceDay(in.Date) || in.Date > today || !garage.ServiceText(in.Source, 255, true) {
		return uuid.Nil, garage.ErrOwnershipCost
	}
	var old *ent.GarageValuationPoint
	var revision int
	if id != uuid.Nil {
		old, err = valuationQuery(db, gid, itemID).Where(garagevaluationpoint.ID(id)).Only(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		revision, exponent = old.Revision, old.CurrencyExponent
	}
	if err := checkServiceRevision(revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	amount := garage.CostAmount{Currency: collection.Currency, Exponent: exponent, Minor: in.AmountMinor}
	if err := amount.Validate(); err != nil {
		return uuid.Nil, err
	}
	if old == nil {
		id = uuid.New()
		err = tx.GarageValuationPoint.Create().SetID(id).SetGroupID(gid).SetEntityID(itemID).SetDate(in.Date).
			SetCurrency(collection.Currency).SetCurrencyExponent(exponent).SetAmountMinor(in.AmountMinor).SetSource(in.Source).Exec(ctx)
	} else {
		err = tx.GarageValuationPoint.UpdateOneID(id).SetDate(in.Date).SetAmountMinor(in.AmountMinor).SetSource(in.Source).AddRevision(1).Exec(ctx)
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, mirrorLatestValuation(ctx, tx, gid, item, id, old)
}

func valuationQuery(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageValuationPointQuery {
	return db.GarageValuationPoint.Query().Where(garagevaluationpoint.GroupID(gid), garagevaluationpoint.EntityID(itemID))
}

func (r *GarageRepository) OwnershipValuation(ctx context.Context, gid, itemID, id uuid.UUID) (OwnershipValuation, error) {
	row, err := valuationQuery(r.db, gid, itemID).Where(garagevaluationpoint.ID(id)).Only(ctx)
	if err != nil {
		return OwnershipValuation{}, err
	}
	return OwnershipValuation{ID: &row.ID, Date: row.Date, Price: garage.CostAmount{Currency: row.Currency,
		Exponent: row.CurrencyExponent, Minor: row.AmountMinor}, Source: row.Source, Revision: row.Revision}, nil
}

func mirrorLatestValuation(ctx context.Context, tx *ent.Tx, gid uuid.UUID, item *ent.Entity, savedID uuid.UUID, old *ent.GarageValuationPoint) error {
	latest, err := valuationQuery(tx.Client(), gid, item.ID).
		Order(ent.Desc(garagevaluationpoint.FieldDate), ent.Desc(garagevaluationpoint.FieldUpdatedAt), ent.Asc(garagevaluationpoint.FieldID)).First(ctx)
	if err != nil {
		return err
	}
	legacyDay := types.DateFromDBTime(item.EstimatedMarketValueDate).String()
	legacyIsOld := old != nil && inventoryValuationMatches(item, legacyDay, old.Date, old.Source, old.AmountMinor, old.CurrencyExponent)
	// An edit to a historical point cannot replace an independent appraisal on the latest date.
	if !legacyIsOld && (latest.Date < legacyDay || latest.Date == legacyDay && latest.ID != savedID) {
		return nil
	}
	return tx.Entity.UpdateOneID(item.ID).SetEstimatedMarketValue(float64(latest.AmountMinor) / math.Pow10(latest.CurrencyExponent)).
		SetEstimatedMarketValueDate(types.DateFromString(latest.Date).Time()).SetEstimatedMarketValueJustification(latest.Source).Exec(ctx)
}

func inventoryValuationMatches(item *ent.Entity, inventoryDay, valuationDay, source string, minor int64, exponent int) bool {
	return inventoryDay == valuationDay && item.EstimatedMarketValue != nil &&
		*item.EstimatedMarketValue == float64(minor)/math.Pow10(exponent) && item.EstimatedMarketValueJustification == source
}
