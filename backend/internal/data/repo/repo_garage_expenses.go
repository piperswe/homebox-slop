package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type GarageExpenseInput struct {
	Date             string              `json:"date"`
	Category         garage.CostCategory `json:"category"`
	Kind             string              `json:"kind"`
	Title            string              `json:"title"`
	Notes            string              `json:"notes,omitempty"`
	AmountMinor      *int64              `json:"amountMinor,omitempty"      extensions:"x-nullable,x-omitempty"`
	Currency         string              `json:"currency,omitempty"`
	ConvertedMinor   *int64              `json:"convertedMinor,omitempty"   extensions:"x-nullable,x-omitempty"`
	ConversionSource string              `json:"conversionSource,omitempty"`
	AttachmentID     *uuid.UUID          `json:"attachmentId,omitempty"     extensions:"x-nullable,x-omitempty"`
	CreditVisitID    *uuid.UUID          `json:"creditVisitId,omitempty"    extensions:"x-nullable,x-omitempty"`
	RenewalTermID    *uuid.UUID          `json:"renewalTermId,omitempty"    extensions:"x-nullable,x-omitempty"`
	CoverageTermID   *uuid.UUID          `json:"coverageTermId,omitempty"   extensions:"x-nullable,x-omitempty"`
	ProjectID        *uuid.UUID          `json:"projectId,omitempty"        extensions:"x-nullable,x-omitempty"`
	PurchaseItemID   *uuid.UUID          `json:"purchaseItemId,omitempty"   extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int                 `json:"expectedRevision"`
	RequestKey       string              `json:"requestKey"`

	// Resolved from the configured registry within the collection transaction.
	CurrencyExponent   int `json:"-"`
	CollectionExponent int `json:"-"`
}

func ResolveGarageExpense(ctx context.Context, db *ent.Client, gid, itemID, expenseID uuid.UUID) (*ent.GarageExpense, error) {
	return db.GarageExpense.Query().Where(garageexpense.ID(expenseID), garageexpense.GroupID(gid), garageexpense.EntityID(itemID),
		garageexpense.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
}

// ValidateGarageEnergyExpense verifies the owner and financial identity before
// adding an energy observation. The caller resolves it inside the group gate.
func ValidateGarageEnergyExpense(row *ent.GarageExpense, gid, itemID uuid.UUID, category garage.CostCategory, day string) error {
	if row.GroupID != gid || row.EntityID != itemID || (category != garage.CostFuel && category != garage.CostCharging) ||
		row.Category != string(category) || row.Kind != garage.ExpenseCharge || row.Date != day {
		return fmt.Errorf("%w: select a matching energy expense for this vehicle and date", garage.ErrOwnershipCost)
	}
	return nil
}

// ApplyGarageExpense participates in the caller's group-gated Garage command.
// Both UI writes and future energy-event writes use this path.
func (r *GarageRepository) ApplyGarageExpense(ctx context.Context, tx *ent.Tx, gid, itemID, expenseID uuid.UUID, in GarageExpenseInput, now time.Time) (uuid.UUID, error) {
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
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
	var old *ent.GarageExpense
	var revision int
	if expenseID != uuid.Nil {
		old, err = ResolveGarageExpense(ctx, tx.Client(), gid, itemID, expenseID)
		if err != nil {
			return uuid.Nil, err
		}
		revision = old.Revision
	}
	if err := checkServiceRevision(revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if old != nil && (old.Date != in.Date || old.Category != string(in.Category) || old.Kind != in.Kind) {
		if err := checkUnlinkedEnergyExpense(ctx, tx, expenseID); err != nil {
			return uuid.Nil, err
		}
	}
	if in.Currency == "" {
		in.Currency, in.CurrencyExponent = collection.Currency, in.CollectionExponent
	}
	in.Currency = strings.ToLower(in.Currency)
	if in.AmountMinor == nil {
		in.CurrencyExponent = 0
	} else if old != nil && old.AmountMinor != nil && old.Currency == in.Currency {
		in.CurrencyExponent = old.CurrencyExponent
	}
	if old != nil && old.ConvertedMinor != nil && old.Currency == in.Currency {
		in.CollectionExponent = old.ConvertedExponent
	}
	if err := validateGarageExpense(in, collection.Currency, today); err != nil {
		return uuid.Nil, err
	}
	if err := validateGarageExpenseReferences(ctx, tx.Client(), gid, itemID, expenseID, in); err != nil {
		return uuid.Nil, err
	}
	var collectionCurrency *string
	if in.AmountMinor != nil {
		collectionCurrency = &collection.Currency
	}
	if in.ConvertedMinor == nil {
		in.CollectionExponent = 0
	}
	return writeGarageExpense(ctx, tx, gid, itemID, expenseID, collectionCurrency, in)
}

func validateGarageExpense(in GarageExpenseInput, collectionCurrency, today string) error {
	if !in.Category.IsExpense() || (in.Kind != garage.ExpenseCharge && in.Kind != garage.ExpenseCredit) ||
		!garage.ValidServiceDay(in.Date) || in.Date > today || !garage.ServiceText(in.Title, 255, true) ||
		!garage.ServiceText(in.Notes, 2500, false) || !garage.ServiceText(in.Currency, 10, true) ||
		(in.CreditVisitID != nil && in.Kind != garage.ExpenseCredit) || (in.PurchaseItemID != nil && in.Kind != garage.ExpenseCharge) {
		return garage.ErrOwnershipCost
	}
	if in.AmountMinor != nil {
		if err := (garage.CostAmount{Currency: in.Currency, Exponent: in.CurrencyExponent, Minor: *in.AmountMinor}).Validate(); err != nil {
			return err
		}
	}
	if in.ConvertedMinor != nil {
		if in.AmountMinor == nil || in.Currency == collectionCurrency || !garage.ServiceText(in.ConversionSource, 255, true) ||
			(*in.AmountMinor == 0) != (*in.ConvertedMinor == 0) {
			return fmt.Errorf("%w: enter the original and confirmed converted amount with its source", garage.ErrOwnershipCost)
		}
		return (garage.CostAmount{Currency: collectionCurrency, Exponent: in.CollectionExponent, Minor: *in.ConvertedMinor}).Validate()
	}
	if in.ConversionSource != "" {
		return fmt.Errorf("%w: enter a confirmed converted amount for the conversion source", garage.ErrOwnershipCost)
	}
	return nil
}

func validateGarageExpenseReferences(ctx context.Context, db *ent.Client, gid, itemID, expenseID uuid.UUID, in GarageExpenseInput) error {
	if in.CreditVisitID != nil {
		if _, err := visitByID(db, gid, itemID, *in.CreditVisitID).OnlyID(ctx); err != nil {
			return err
		}
	}
	if in.PurchaseItemID != nil {
		if *in.PurchaseItemID == itemID {
			return garage.ErrOwnershipCost
		}
		if _, err := usageItem(ctx, db, gid, *in.PurchaseItemID); err != nil {
			return err
		}
		exists, err := db.GarageExpense.Query().Where(garageexpense.PurchaseItemID(*in.PurchaseItemID), garageexpense.IDNEQ(expenseID)).Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("%w: this purchase already has an expense", garage.ErrOwnershipCost)
		}
	}
	if err := validateExpenseTerms(ctx, db, gid, in); err != nil {
		return err
	}
	if in.ProjectID != nil {
		if _, err := restorationProject(ctx, db, gid, itemID, *in.ProjectID); err != nil {
			return err
		}
	}
	if in.AttachmentID != nil {
		_, err := db.Attachment.Query().Where(attachment.ID(*in.AttachmentID),
			attachment.HasEntityWith(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)))).OnlyID(ctx)
		return err
	}
	return nil
}

func writeGarageExpense(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, collectionCurrency *string, in GarageExpenseInput) (uuid.UUID, error) {
	if id == uuid.Nil {
		id = uuid.New()
		return id, tx.GarageExpense.Create().SetID(id).SetGroupID(gid).SetEntityID(itemID).SetDate(in.Date).
			SetCategory(string(in.Category)).SetKind(in.Kind).SetTitle(in.Title).SetNotes(in.Notes).
			SetNillableAmountMinor(in.AmountMinor).SetCurrency(in.Currency).SetCurrencyExponent(in.CurrencyExponent).
			SetNillableCollectionCurrency(collectionCurrency).SetNillableConvertedMinor(in.ConvertedMinor).
			SetConvertedExponent(in.CollectionExponent).SetConversionSource(in.ConversionSource).
			SetNillableAttachmentID(in.AttachmentID).SetNillableCreditVisitID(in.CreditVisitID).SetNillableRenewalTermID(in.RenewalTermID).
			SetNillableCoverageTermID(in.CoverageTermID).SetNillableProjectID(in.ProjectID).
			SetNillablePurchaseItemID(in.PurchaseItemID).Exec(ctx)
	}
	update := tx.GarageExpense.UpdateOneID(id).SetDate(in.Date).SetCategory(string(in.Category)).SetKind(in.Kind).
		SetTitle(in.Title).SetNotes(in.Notes).SetCurrency(in.Currency).SetCurrencyExponent(in.CurrencyExponent).
		SetConvertedExponent(in.CollectionExponent).SetConversionSource(in.ConversionSource).AddRevision(1)
	if in.AmountMinor == nil {
		update.ClearAmountMinor()
	} else {
		update.SetAmountMinor(*in.AmountMinor)
	}
	if collectionCurrency == nil {
		update.ClearCollectionCurrency()
	} else {
		update.SetCollectionCurrency(*collectionCurrency)
	}
	if in.ConvertedMinor == nil {
		update.ClearConvertedMinor()
	} else {
		update.SetConvertedMinor(*in.ConvertedMinor)
	}
	if in.AttachmentID == nil {
		update.ClearAttachmentID()
	} else {
		update.SetAttachmentID(*in.AttachmentID)
	}
	if in.CreditVisitID == nil {
		update.ClearCreditVisitID()
	} else {
		update.SetCreditVisitID(*in.CreditVisitID)
	}
	if in.PurchaseItemID == nil {
		update.ClearPurchaseItemID()
	} else {
		update.SetPurchaseItemID(*in.PurchaseItemID)
	}
	if in.RenewalTermID != nil {
		update.SetRenewalTermID(*in.RenewalTermID)
	} else {
		update.ClearRenewalTermID()
	}
	if in.CoverageTermID != nil {
		update.SetCoverageTermID(*in.CoverageTermID)
	} else {
		update.ClearCoverageTermID()
	}
	if in.ProjectID == nil {
		update.ClearProjectID()
	} else {
		update.SetProjectID(*in.ProjectID)
	}
	return id, update.Exec(ctx)
}

func (r *GarageRepository) DeleteGarageExpense(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, revision int) (uuid.UUID, error) {
	row, err := ResolveGarageExpense(ctx, tx.Client(), gid, itemID, id)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, revision); err != nil {
		return uuid.Nil, err
	}
	if err := checkUnlinkedEnergyExpense(ctx, tx, id); err != nil {
		return uuid.Nil, err
	}
	return id, tx.GarageExpense.DeleteOneID(id).Exec(ctx)
}

func checkUnlinkedEnergyExpense(ctx context.Context, tx *ent.Tx, id uuid.UUID) error {
	linked, err := tx.GarageEnergyEvent.Query().Where(garageenergyevent.ExpenseIDEQ(id)).Exist(ctx)
	if err != nil {
		return err
	}
	if linked {
		return ErrEnergyExpenseInUse
	}
	return nil
}

func (r *GarageRepository) GarageExpense(ctx context.Context, gid, itemID, id uuid.UUID) (*ent.GarageExpense, error) {
	return ResolveGarageExpense(ctx, r.db, gid, itemID, id)
}

func validateExpenseTerms(ctx context.Context, db *ent.Client, gid uuid.UUID, in GarageExpenseInput) error {
	scope := entity.HasGroupWith(group.ID(gid))
	if in.RenewalTermID != nil {
		if in.Category != garage.CostRegistration {
			return fmt.Errorf("%w: link a statutory term to a registration cost", garage.ErrOwnershipCost)
		}
		if _, err := db.GarageRenewalTerm.Query().Where(garagerenewalterm.ID(*in.RenewalTermID),
			garagerenewalterm.HasEntityWith(scope)).OnlyID(ctx); err != nil {
			return err
		}
	}
	if in.CoverageTermID != nil {
		_, err := db.GarageCoverageTerm.Query().Where(garagecoverageterm.ID(*in.CoverageTermID),
			garagecoverageterm.HasEntityWith(scope)).OnlyID(ctx)
		return err
	}
	return nil
}
