package repo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var ErrDispositionConflict = errors.New("use the Garage disposition editor to change this vehicle's disposition")

type DispositionInput struct {
	garage.DispositionFields
	AmountMinor        *int64                 `json:"amountMinor,omitempty"        extensions:"x-nullable,x-omitempty"`
	KeepAmount         bool                   `json:"keepAmount,omitempty"         extensions:"x-nullable,x-omitempty"`
	ExpectedUpdatedAt  time.Time              `json:"expectedUpdatedAt"`
	RequestKey         string                 `json:"requestKey"`
	ReviewDisposition  bool                   `json:"reviewDisposition"`
	GarageSaleIncludes []RetainedInstallation `json:"garageSaleIncludes,omitempty" extensions:"x-nullable,x-omitempty"`
	GarageSaleKeeps    []RetainedComponent    `json:"garageSaleKeeps,omitempty"    extensions:"x-nullable,x-omitempty"`
}

type DispositionClear struct {
	ExpectedUpdatedAt   time.Time `json:"expectedUpdatedAt"`
	RequestKey          string    `json:"requestKey"`
	ConfirmGarageResume bool      `json:"confirmGarageResume"`
}

func itemLifecycle(item *ent.Entity) garage.Lifecycle {
	if item.GarageDispositionKind != "" {
		return garage.Former
	}
	return garage.ItemLifecycle(item.Archived, item.SoldDate)
}

func dispositionFields(item *ent.Entity) *garage.DispositionFields {
	if item.GarageDispositionKind != "" {
		return &garage.DispositionFields{Kind: garage.DispositionKind(item.GarageDispositionKind),
			Precision: garage.DispositionPrecision(item.GarageDispositionPrecision),
			Date:      item.GarageDispositionDate, Notes: item.GarageDispositionNotes}
	}
	if garage.HasInventoryDate(item.SoldDate) {
		return &garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionDay,
			Date: types.DateFromDBTime(item.SoldDate).String(), Notes: item.SoldNotes}
	}
	return nil
}

func itemDisposition(item *ent.Entity, currency string, exponent int) *garage.Disposition {
	fields := dispositionFields(item)
	if fields == nil {
		return nil
	}
	return &garage.Disposition{DispositionFields: *fields,
		Proceeds: garage.InventoryAmount(item.SoldPrice, currency, exponent, item.GarageSalePriceKnown)}
}

func dispositionLastDay(item *ent.Entity) string {
	if fields := dispositionFields(item); fields != nil {
		days, _ := fields.Bounds()
		return days.To
	}
	return ""
}

func checkDispositionVersion(item *ent.Entity, version time.Time) error {
	if item.Edges.VehicleProfile == nil || !meterEligible(item) {
		return ErrGarageIdentity
	}
	if version.IsZero() || !item.UpdatedAt.Equal(version) {
		return ErrServiceRevision
	}
	return nil
}

// salePrice returns the amount to store. A kept amount stays exactly as it was
// recorded, but must be one that a backup of the sale can be restored with.
func salePrice(item *ent.Entity, minor *int64, keep bool, currency string, exponent int) (float64, bool, error) {
	if keep {
		if minor != nil {
			return 0, false, fmt.Errorf("%w: send a new amount or keep the recorded one, not both", garage.ErrOwnershipCost)
		}
		if err := garage.ValidateRecordedAmount(item.SoldPrice, currency, exponent, item.GarageSalePriceKnown); err != nil {
			return 0, false, err
		}
		return item.SoldPrice, item.GarageSalePriceKnown, nil
	}
	if minor == nil {
		return 0, false, nil
	}
	amount := garage.CostAmount{Minor: *minor, Exponent: exponent, Currency: currency}
	if err := amount.Validate(); err != nil {
		return 0, false, err
	}
	return float64(amount.Minor) / math.Pow10(exponent), true, nil
}

func (r *GarageRepository) ApplyDisposition(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in DispositionInput, exponent int, now time.Time, imported bool) (uuid.UUID, error) {
	item, err := vehicleItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkDispositionVersion(item, in.ExpectedUpdatedAt); err != nil {
		return uuid.Nil, err
	}
	if imported && dispositionFields(item) != nil {
		return uuid.Nil, ErrDispositionConflict
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := in.Validate(); err != nil {
		return uuid.Nil, err
	}
	days, _ := in.Bounds()
	if !in.ReviewDisposition || days.From > today || (days.To != "" && days.To < types.DateFromDBTime(item.PurchaseDate).String()) {
		return uuid.Nil, fmt.Errorf("%w: review the disposition and choose a period consistent with acquisition and today", garage.ErrOwnershipCost)
	}
	price, known, err := salePrice(item, in.AmountMinor, in.KeepAmount, collection.Currency, exponent)
	if err != nil {
		return uuid.Nil, err
	}
	update := tx.Entity.UpdateOneID(itemID).SetGarageDispositionKind(string(in.Kind)).
		SetGarageDispositionPrecision(string(in.Precision)).SetGarageDispositionDate(in.Date).
		SetGarageDispositionNotes(in.Notes).SetSoldPrice(price).SetGarageSalePriceKnown(known)
	if in.Precision == garage.DispositionDay {
		day := types.DateFromString(in.Date).Time()
		if err := checkPartsSale(ctx, tx.Client(), gid, itemID, day, in.GarageSaleIncludes, in.GarageSaleKeeps); err != nil {
			return uuid.Nil, err
		}
		if in.Kind == garage.DispositionSale {
			update.SetSoldDate(day)
		} else {
			update.ClearSoldDate()
		}
	} else {
		if len(in.GarageSaleIncludes)+len(in.GarageSaleKeeps) != 0 {
			return uuid.Nil, ErrPartsSale
		}
		update.ClearSoldDate()
	}
	if err := disconnectCables(ctx, tx.Client(), gid, itemID, nil); err != nil {
		return uuid.Nil, err
	}
	if err := update.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	return itemID, markGarageRemindersDirty(ctx, tx, gid)
}

func (r *GarageRepository) ClearDisposition(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in DispositionClear) (uuid.UUID, error) {
	item, err := vehicleItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkDispositionVersion(item, in.ExpectedUpdatedAt); err != nil {
		return uuid.Nil, err
	}
	if !in.ConfirmGarageResume {
		return uuid.Nil, ErrGarageResume
	}
	if dispositionFields(item) == nil {
		return itemID, nil
	}
	// The buyer and sale notes belong to the item, not to the disposition. A
	// plain inventory sale is only a date, so undoing it leaves the price too.
	update := tx.Entity.UpdateOneID(itemID).ClearSoldDate()
	if item.GarageDispositionKind != "" {
		update.SetGarageDispositionKind("").SetGarageDispositionPrecision("").SetGarageDispositionDate("").
			SetGarageDispositionNotes("").SetSoldPrice(0).SetGarageSalePriceKnown(false)
	}
	if err := update.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	// An explicit clear removes the accepted disposition, so its source can
	// be reviewed again. The indexed document and other imported facts stay.
	_, err = tx.CaptureSource.Delete().Where(capturesource.GroupID(gid),
		capturesource.EntityID(itemID), capturesource.ItemDisposition(true)).Exec(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return itemID, markGarageRemindersDirty(ctx, tx, gid)
}
