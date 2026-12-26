package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
)

func invoiceByID(db *ent.Client, gid, id uuid.UUID) *ent.ServiceInvoiceQuery {
	return db.ServiceInvoice.Query().Where(serviceinvoice.GroupID(gid), serviceinvoice.ID(id))
}

func invoiceAllocations(db *ent.Client, id uuid.UUID) *ent.InvoiceAllocationQuery {
	return db.InvoiceAllocation.Query().Where(invoiceallocation.InvoiceID(id)).WithVisit().
		Order(ent.Asc(invoiceallocation.FieldID))
}

func (r *GarageRepository) SaveServiceInvoice(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, in ServiceInvoiceInput, exponent int, settings ServicePartSettings, now time.Time) (uuid.UUID, error) {
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateInvoice(in, g.Currency); err != nil {
		return uuid.Nil, err
	}
	old, existing, err := loadInvoiceEdit(ctx, tx.Client(), gid, id, in)
	if err != nil {
		return uuid.Nil, err
	}
	var oldProvider *uuid.UUID
	var oldName string
	if old != nil {
		oldProvider, oldName = old.ProviderID, old.ProviderName
		exponent = old.CurrencyExponent
	}
	name, err := serviceProviderName(ctx, tx.Client(), gid, in.ProviderID, oldProvider, oldName)
	if err != nil {
		return uuid.Nil, err
	}
	id, err = writeInvoice(ctx, tx, gid, old, in, exponent, name)
	if err != nil {
		return uuid.Nil, err
	}
	effects := &serviceVisitEffects{settings: settings}
	for i, item := range in.Items {
		visit := item.Visit
		visit.InvoiceNumber, visit.ProviderID = in.Number, in.ProviderID
		var visitID uuid.UUID
		if item.VisitID != nil {
			visitID = *item.VisitID
			if existing[visitID] != item.ItemID {
				return uuid.Nil, ErrServiceInvoice
			}
		}
		result, err := r.applyServiceVisit(ctx, tx, gid, item.ItemID, visitID, visit, exponent, now, true, effects)
		if err != nil {
			return uuid.Nil, fmt.Errorf("allocation %d: %w", i+1, err)
		}
		if err := writeAllocation(ctx, tx, id, result, *visit.TotalMinor, old != nil); err != nil {
			return uuid.Nil, err
		}
	}
	if err := effects.apply(ctx, r, tx, gid, now); err != nil {
		return uuid.Nil, err
	}
	return id, writeServiceEvidence(ctx, tx, gid, serviceParent{invoice: &id}, in.Evidence)
}

func validateInvoice(in ServiceInvoiceInput, currency string) error {
	if !garage.ServiceText(in.Number, 200, false) || in.TotalMinor < 0 || in.TotalMinor > garage.MaxMinorUnits ||
		in.Currency != currency || len(in.Items) < 2 || len(in.Items) > 25 {
		return fmt.Errorf("%w: enter a collection-currency invoice with between 2 and 25 allocations", garage.ErrServiceInput)
	}
	seen := make(map[uuid.UUID]bool, len(in.Items))
	var sum int64
	for _, item := range in.Items {
		cost := item.Visit.ServiceCost
		if err := cost.Validate(currency); err != nil {
			return err
		}
		if seen[item.ItemID] || cost.TotalMinor == nil || (cost.CostKind != "actual" && cost.CostKind != "no_charge") {
			return fmt.Errorf("%w: allocate the paid amount once per item", garage.ErrServiceInput)
		}
		sum += *cost.TotalMinor
		seen[item.ItemID] = true
	}
	if sum != in.TotalMinor {
		return fmt.Errorf("%w: invoice allocations must equal the paid total", garage.ErrServiceInput)
	}
	return nil
}

func loadInvoiceEdit(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in ServiceInvoiceInput) (*ent.ServiceInvoice, map[uuid.UUID]uuid.UUID, error) {
	if id == uuid.Nil {
		return nil, nil, checkServiceRevision(0, in.ExpectedRevision)
	}
	old, err := invoiceByID(db, gid, id).Only(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := checkServiceRevision(old.Revision, in.ExpectedRevision); err != nil {
		return nil, nil, err
	}
	allocations, err := invoiceAllocations(db, id).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(allocations) != len(in.Items) {
		return nil, nil, ErrServiceInvoice
	}
	existing := make(map[uuid.UUID]uuid.UUID, len(allocations))
	for _, a := range allocations {
		existing[a.VisitID] = a.Edges.Visit.EntityID
	}
	for _, item := range in.Items {
		if item.VisitID == nil {
			return nil, nil, ErrServiceInvoice
		}
	}
	return old, existing, nil
}

func writeInvoice(ctx context.Context, tx *ent.Tx, gid uuid.UUID, old *ent.ServiceInvoice, in ServiceInvoiceInput, exponent int, name string) (uuid.UUID, error) {
	if old == nil {
		id := uuid.New()
		return id, tx.ServiceInvoice.Create().SetID(id).SetGroupID(gid).SetPriceCurrency(in.Currency).
			SetCurrencyExponent(exponent).SetTotalMinor(in.TotalMinor).SetNumber(in.Number).
			SetNillableProviderID(in.ProviderID).SetProviderName(name).Exec(ctx)
	}
	update := tx.ServiceInvoice.UpdateOneID(old.ID).SetPriceCurrency(in.Currency).SetCurrencyExponent(exponent).
		SetTotalMinor(in.TotalMinor).SetNumber(in.Number).SetProviderName(name).AddRevision(1)
	if in.ProviderID != nil {
		update.SetProviderID(*in.ProviderID)
	} else {
		update.ClearProviderID()
	}
	return old.ID, update.Exec(ctx)
}

func writeAllocation(ctx context.Context, tx *ent.Tx, invoiceID, visitID uuid.UUID, amount int64, editing bool) error {
	if editing {
		n, err := tx.InvoiceAllocation.Update().Where(invoiceallocation.InvoiceID(invoiceID), invoiceallocation.VisitID(visitID)).
			SetAmountMinor(amount).Save(ctx)
		if err == nil && n != 1 {
			return ErrServiceInvoice
		}
		return err
	}
	return tx.InvoiceAllocation.Create().SetInvoiceID(invoiceID).SetVisitID(visitID).SetAmountMinor(amount).Exec(ctx)
}

func (r *GarageRepository) DeleteServiceInvoice(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, revision int, now time.Time) (uuid.UUID, error) {
	invoice, err := invoiceByID(tx.Client(), gid, id).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(invoice.Revision, revision); err != nil {
		return uuid.Nil, err
	}
	allocations, err := invoiceAllocations(tx.Client(), id).All(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	parents := make([]serviceParent, 0, len(allocations))
	for _, allocation := range allocations {
		parents = append(parents, serviceParent{visit: &allocation.VisitID})
	}
	if err := deleteServiceLineEffects(ctx, tx, gid, now, parents...); err != nil {
		return uuid.Nil, err
	}
	if err := tx.ServiceInvoice.DeleteOneID(id).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	for _, a := range allocations {
		if err := tx.MaintenanceEntry.DeleteOneID(a.Edges.Visit.EntryID).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

func (r *GarageRepository) ServiceInvoice(ctx context.Context, gid, id uuid.UUID) (ServiceInvoiceView, error) {
	row, err := invoiceByID(r.db, gid, id).Only(ctx)
	if err != nil {
		return ServiceInvoiceView{}, err
	}
	out := ServiceInvoiceView{ID: id, Revision: row.Revision, Currency: *row.PriceCurrency,
		CurrencyExponent: row.CurrencyExponent, TotalMinor: *row.TotalMinor, Number: row.Number,
		ProviderID: row.ProviderID, ProviderName: row.ProviderName, Visits: []ServiceVisit{}}
	allocations, err := invoiceAllocations(r.db, id).All(ctx)
	if err != nil {
		return out, err
	}
	for _, a := range allocations {
		visit, err := r.ServiceVisit(ctx, gid, a.Edges.Visit.EntityID, a.VisitID)
		if err != nil {
			return out, err
		}
		out.Visits = append(out.Visits, visit)
	}
	out.Evidence, err = readServiceEvidence(ctx, r.db, serviceParent{invoice: &id})
	return out, err
}
