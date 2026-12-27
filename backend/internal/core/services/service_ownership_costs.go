package services

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type GarageExpenseView struct {
	ID               uuid.UUID           `json:"id"`
	ItemID           uuid.UUID           `json:"itemId"`
	Revision         int                 `json:"revision"`
	Date             string              `json:"date"`
	Category         garage.CostCategory `json:"category"`
	Kind             string              `json:"kind"`
	Title            string              `json:"title"`
	Notes            string              `json:"notes"`
	Currency         string              `json:"currency"`
	AmountMinor      *int64              `json:"amountMinor,omitempty"      extensions:"x-nullable,x-omitempty"`
	CurrencyExponent int                 `json:"currencyExponent"`
	Converted        *garage.CostAmount  `json:"converted,omitempty"        extensions:"x-nullable,x-omitempty"`
	ConversionSource string              `json:"conversionSource,omitempty"`
	AttachmentID     *uuid.UUID          `json:"attachmentId,omitempty"     extensions:"x-nullable,x-omitempty"`
	CreditVisitID    *uuid.UUID          `json:"creditVisitId,omitempty"    extensions:"x-nullable,x-omitempty"`
	RenewalTermID    *uuid.UUID          `json:"renewalTermId,omitempty"    extensions:"x-nullable,x-omitempty"`
	CoverageTermID   *uuid.UUID          `json:"coverageTermId,omitempty"   extensions:"x-nullable,x-omitempty"`
	ProjectID        *uuid.UUID          `json:"projectId,omitempty"        extensions:"x-nullable,x-omitempty"`
	PurchaseItemID   *uuid.UUID          `json:"purchaseItemId,omitempty"   extensions:"x-nullable,x-omitempty"`
}

func (s *GarageService) OwnershipCosts(ctx Context, itemID uuid.UUID, filter repo.OwnershipFilter, now time.Time) (repo.OwnershipReport, error) {
	return s.repos.Garage.OwnershipReport(ctx, ctx.GID, itemID, filter, s.decimalExponent, now, s.emergencyStop)
}

func (s *GarageService) OwnershipCSV(ctx Context, w io.Writer, itemID uuid.UUID, filter repo.OwnershipFilter, now time.Time) error {
	events, dispositions, period, err := s.repos.Garage.OwnershipCostEvents(ctx, ctx.GID, itemID, filter, s.decimalExponent, now)
	if err != nil {
		return err
	}
	return garage.WriteOwnershipCSV(w, period, filter.Category, events, dispositions...)
}

func (s *GarageService) GarageExpense(ctx Context, itemID, id uuid.UUID) (GarageExpenseView, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return GarageExpenseView{}, err
	}
	row, err := s.repos.Garage.GarageExpense(ctx, ctx.GID, itemID, id)
	if err != nil {
		return GarageExpenseView{}, err
	}
	out := GarageExpenseView{ID: row.ID, ItemID: row.EntityID, Revision: row.Revision, Date: row.Date,
		Category: garage.CostCategory(row.Category), Kind: row.Kind, Title: row.Title, Notes: row.Notes,
		Currency: row.Currency, AmountMinor: row.AmountMinor, CurrencyExponent: row.CurrencyExponent, ConversionSource: row.ConversionSource,
		AttachmentID: row.AttachmentID, CreditVisitID: row.CreditVisitID, RenewalTermID: row.RenewalTermID, CoverageTermID: row.CoverageTermID, ProjectID: row.ProjectID, PurchaseItemID: row.PurchaseItemID}
	if row.ConvertedMinor != nil && row.CollectionCurrency != nil {
		out.Converted = &garage.CostAmount{Currency: *row.CollectionCurrency, Exponent: row.ConvertedExponent, Minor: *row.ConvertedMinor}
	}
	return out, nil
}

// ApplyGarageExpense resolves trusted precision and applies an expense in the
// caller's Garage command transaction, including when an energy record owns it.
func (s *GarageService) ApplyGarageExpense(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in repo.GarageExpenseInput, now time.Time) (uuid.UUID, error) {
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	in.CollectionExponent, err = s.decimalExponent(collection.Currency)
	if err != nil {
		return uuid.Nil, err
	}
	if in.Currency != "" {
		in.CurrencyExponent, err = s.decimalExponent(in.Currency)
		if err != nil {
			return uuid.Nil, err
		}
	}
	return s.repos.Garage.ApplyGarageExpense(ctx, tx, gid, itemID, id, in, now)
}

func (s *GarageService) SaveGarageExpense(ctx Context, itemID, id uuid.UUID, in repo.GarageExpenseInput, now time.Time) (GarageExpenseView, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return GarageExpenseView{}, err
	}
	in.Currency = strings.ToLower(in.Currency)
	id, err := s.usageCommand(ctx, now, "garage_expense_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Expense    repo.GarageExpenseInput
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.ApplyGarageExpense(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	if err != nil {
		return GarageExpenseView{}, err
	}
	return s.GarageExpense(ctx, itemID, id)
}

func (s *GarageService) DeleteGarageExpense(ctx Context, itemID, id uuid.UUID, in repo.ServiceCommand, now time.Time) error {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return err
	}
	_, err := s.usageCommand(ctx, now, "garage_expense_delete", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Revision   int
	}{itemID, id, in.ExpectedRevision}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteGarageExpense(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	return err
}

func (s *GarageService) OwnershipValuationSave(ctx Context, itemID, id uuid.UUID, in repo.OwnershipValuationInput, now time.Time) (repo.OwnershipValuation, error) {
	if err := RequireGaragePrivateAccess(ctx); err != nil {
		return repo.OwnershipValuation{}, err
	}
	id, err := s.usageCommand(ctx, now, "garage_valuation_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Valuation  repo.OwnershipValuationInput
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		exponent, err := s.ownershipCollectionExponent(ctx, tx, ctx.GID)
		if err != nil {
			return uuid.Nil, err
		}
		return s.repos.Garage.ApplyOwnershipValuation(ctx, tx, ctx.GID, itemID, id, in, exponent, now)
	})
	if err != nil {
		return repo.OwnershipValuation{}, err
	}
	return s.repos.Garage.OwnershipValuation(ctx, ctx.GID, itemID, id)
}

func (s *GarageService) GarageSaleChecklist(ctx Context, itemID uuid.UUID, now time.Time) (repo.GarageSaleChecklist, error) {
	return s.repos.Garage.SaleChecklist(ctx, ctx.GID, itemID, now)
}

func (s *GarageService) SaveOwnershipTransaction(ctx Context, itemID uuid.UUID, in repo.OwnershipTransactionInput, sale bool, now time.Time) (repo.OwnershipReport, error) {
	name := "garage_purchase_save"
	if sale {
		name = "garage_sale_save"
	}
	_, err := s.usageCommand(ctx, now, name, in.RequestKey, struct {
		ItemID uuid.UUID
		Input  repo.OwnershipTransactionInput
	}{itemID, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		exponent, err := s.ownershipCollectionExponent(ctx, tx, ctx.GID)
		if err != nil {
			return uuid.Nil, err
		}
		return s.repos.Garage.ApplyOwnershipTransaction(ctx, tx, ctx.GID, itemID, in, sale, exponent, now)
	})
	if err != nil {
		return repo.OwnershipReport{}, err
	}
	return s.OwnershipCosts(ctx, itemID, repo.OwnershipFilter{}, now)
}

func (s *GarageService) ownershipCollectionExponent(ctx context.Context, tx *ent.Tx, gid uuid.UUID) (int, error) {
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return 0, err
	}
	return s.decimalExponent(collection.Currency)
}

func (s *GarageService) SaveDisposition(ctx Context, itemID uuid.UUID, in repo.DispositionInput, now time.Time) (repo.OwnershipReport, error) {
	_, err := s.usageCommand(ctx, now, "garage_disposition_save", in.RequestKey, struct {
		ItemID uuid.UUID
		Input  repo.DispositionInput
	}{itemID, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.applyDisposition(ctx, tx, itemID, in, now, false)
	})
	if err != nil {
		return repo.OwnershipReport{}, err
	}
	return s.OwnershipCosts(ctx, itemID, repo.OwnershipFilter{}, now)
}

func (s *GarageService) applyDisposition(ctx Context, tx *ent.Tx, itemID uuid.UUID, in repo.DispositionInput, now time.Time, imported bool) (uuid.UUID, error) {
	exponent, err := s.ownershipCollectionExponent(ctx, tx, ctx.GID)
	if err != nil {
		return uuid.Nil, err
	}
	return s.repos.Garage.ApplyDisposition(ctx, tx, ctx.GID, itemID, in, exponent, now, imported)
}

func (s *GarageService) ClearDisposition(ctx Context, itemID uuid.UUID, in repo.DispositionClear, now time.Time) (repo.OwnershipReport, error) {
	_, err := s.usageCommand(ctx, now, "garage_disposition_clear", in.RequestKey, struct {
		ItemID uuid.UUID
		Input  repo.DispositionClear
	}{itemID, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ClearDisposition(ctx, tx, ctx.GID, itemID, in)
	})
	if err != nil {
		return repo.OwnershipReport{}, err
	}
	return s.OwnershipCosts(ctx, itemID, repo.OwnershipFilter{}, now)
}
