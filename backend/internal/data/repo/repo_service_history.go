package repo

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
)

func historyByID(db *ent.Client, gid, itemID, id uuid.UUID) *ent.HistoricalEventQuery {
	return db.HistoricalEvent.Query().Where(historicalevent.GroupID(gid), historicalevent.EntityID(itemID), historicalevent.ID(id))
}

type historicalWrite struct {
	in       HistoricalServiceInput
	provider string
	exponent int
}

func (r *GarageRepository) SaveHistoricalService(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in HistoricalServiceInput, exponent int, now time.Time) (uuid.UUID, error) {
	if err := validateHistoricalParts(in); err != nil {
		return uuid.Nil, err
	}
	item, err := serviceItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := serviceDay(g.GarageTimeZone, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateHistorical(in, today, g.Currency); err != nil {
		return uuid.Nil, err
	}
	old, err := existingHistorical(ctx, tx.Client(), gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	dateChanged := old == nil || old.Precision != in.Precision || old.DateFrom != in.DateFrom || old.DateTo != in.DateTo
	if dateChanged && dispositionLastDay(item) != "" && in.DateFrom > dispositionLastDay(item) {
		return uuid.Nil, fmt.Errorf("%w: the reported work follows the item's sale date", garage.ErrServiceInput)
	}

	var oldID *uuid.UUID
	var oldName string
	if old != nil {
		oldID, oldName = old.ProviderID, old.ProviderName
	}
	name, err := serviceProviderName(ctx, tx.Client(), gid, in.ProviderID, oldID, oldName)
	if err != nil {
		return uuid.Nil, err
	}
	w := historicalWrite{in: in, provider: name, exponent: exponent}
	if in.TotalMinor == nil {
		w.exponent = 0
	} else if old != nil && old.TotalMinor != nil {
		w.exponent = old.CurrencyExponent
	}
	id, err = w.save(ctx, tx, gid, itemID, id)
	if err != nil {
		return uuid.Nil, err
	}
	p := serviceParent{history: &id}
	stock := new(stockEdit)
	if err := stock.capture(ctx, tx, gid, p); err != nil {
		return uuid.Nil, err
	}
	if in.DateFrom != "" {
		if err := checkInstallationLineBounds(ctx, tx.Client(), in.DateFrom, in.DateTo, p.lines()); err != nil {
			return uuid.Nil, err
		}
	}
	if err := writeServiceLines(ctx, tx, gid, itemID, p, in.Lines, in.TotalMinor, in.ReplaceReceiptLines); err != nil {
		return uuid.Nil, err
	}
	if err := checkWheelMeasurementLines(ctx, tx.Client(), gid, p.lines()); err != nil {
		return uuid.Nil, err
	}
	if err := stock.add(ctx, tx, p, in.Lines, in.DateFrom, old != nil && old.DateFrom != in.DateFrom); err != nil {
		return uuid.Nil, err
	}
	if err := stock.apply(ctx, tx, gid, now); err != nil {
		return uuid.Nil, err
	}
	var effects serviceVisitEffects
	if err := effects.addParts(ctx, tx, gid, itemID, p, in.DateFrom, in.DateTo, in.Lines, now); err != nil {
		return uuid.Nil, err
	}
	unchangedDates := old != nil && old.DateFrom == in.DateFrom && old.DateTo == in.DateTo
	if err := checkComponentServiceDates(ctx, tx.Client(), gid, itemID, in.DateFrom, in.DateTo, unchangedDates, p.lines()); err != nil {
		return uuid.Nil, err
	}
	return id, writeServiceEvidence(ctx, tx, gid, p, in.Evidence)
}

func (w historicalWrite) save(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID) (uuid.UUID, error) {
	if err := garage.ValidateCurrencyExponent(w.in.Currency, w.exponent); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		id = uuid.New()
		return id, w.create(ctx, tx, gid, itemID, id)
	}
	return id, w.update(ctx, tx, id)
}

func validateHistoricalParts(in HistoricalServiceInput) error {
	for _, line := range in.Lines {
		if len(line.PartActions) != 0 {
			return fmt.Errorf("%w: enter confirmed fitments with an exact service visit or as separate installation history", garage.ErrInstallationInput)
		}
	}
	return nil
}

func existingHistorical(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, revision int) (*ent.HistoricalEvent, error) {
	if id == uuid.Nil {
		return nil, checkServiceRevision(0, revision)
	}
	row, err := historyByID(db, gid, itemID, id).Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkServiceRevision(row.Revision, revision); err != nil {
		return nil, err
	}
	if row.ReconciledVisitID != nil {
		return nil, ErrServiceReconciled
	}
	return row, nil
}

func validateHistorical(in HistoricalServiceInput, today, currency string) error {
	if !garage.ServiceText(in.Title, 255, true) || !garage.ServiceText(in.Notes, 2500, false) ||
		!slices.Contains([]string{"verified", "reported", "uncertain"}, in.Confidence) ||
		!slices.Contains([]string{"invoice", "service_book", "seller", "recollection", "other"}, in.Provenance) {
		return garage.ErrServiceInput
	}
	if err := in.HistoricalDate.Validate(today); err != nil {
		return err
	}
	if err := in.ServiceCost.Validate(currency); err != nil {
		return err
	}
	if in.ReportedReading == "" && in.ReadingUnit == "" {
		return nil
	}
	for _, unit := range garage.MeterUnits() {
		if unit.Key == in.ReadingUnit {
			_, err := garage.NormalizeQuantity(in.ReportedReading, unit.Key, unit.Dimension)
			return err
		}
	}
	return fmt.Errorf("%w: provide a supported unit for the reported reading", garage.ErrServiceInput)
}

func (w historicalWrite) create(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID) error {
	in := w.in
	q := tx.HistoricalEvent.Create().SetID(id).SetGroupID(gid).SetEntityID(itemID).
		SetTitle(in.Title).SetNotes(in.Notes).SetPrecision(in.Precision).SetDateFrom(in.DateFrom).SetDateTo(in.DateTo).
		SetConfidence(in.Confidence).SetProvenance(in.Provenance).SetReportedReading(in.ReportedReading).SetReadingUnit(in.ReadingUnit).
		SetNillableProviderID(in.ProviderID).SetProviderName(w.provider).SetPayer(in.Payer).SetCostKind(in.CostKind).
		SetCurrencyExponent(w.exponent).SetNillableTotalMinor(in.TotalMinor)
	if in.TotalMinor != nil {
		q.SetPriceCurrency(in.Currency)
	}
	return q.Exec(ctx)
}

func (w historicalWrite) update(ctx context.Context, tx *ent.Tx, id uuid.UUID) error {
	in := w.in
	q := tx.HistoricalEvent.UpdateOneID(id).
		SetTitle(in.Title).SetNotes(in.Notes).SetPrecision(in.Precision).SetDateFrom(in.DateFrom).SetDateTo(in.DateTo).
		SetConfidence(in.Confidence).SetProvenance(in.Provenance).SetReportedReading(in.ReportedReading).SetReadingUnit(in.ReadingUnit).
		SetProviderName(w.provider).SetPayer(in.Payer).SetCostKind(in.CostKind).SetCurrencyExponent(w.exponent).AddRevision(1)
	if in.ProviderID != nil {
		q.SetProviderID(*in.ProviderID)
	} else {
		q.ClearProviderID()
	}
	if in.TotalMinor != nil {
		q.SetPriceCurrency(in.Currency).SetTotalMinor(*in.TotalMinor)
	} else {
		q.ClearPriceCurrency().ClearTotalMinor()
	}
	return q.Exec(ctx)
}

func (r *GarageRepository) ReconcileHistoricalService(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ReconcileServiceInput, now time.Time) (uuid.UUID, error) {
	h, err := existingHistorical(ctx, tx.Client(), gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	if in.Reading != nil && in.Reading.ReadingID == nil {
		return uuid.Nil, fmt.Errorf("%w: select an independently confirmed reading or leave it unknown", garage.ErrServiceInput)
	}
	if h.DateFrom != "" && (in.Date < h.DateFrom || in.Date > h.DateTo) {
		return uuid.Nil, fmt.Errorf("%w: the exact date falls outside the reported bounds", garage.ErrServiceInput)
	}
	visit := ServiceVisitInput{Title: h.Title, Notes: h.Notes, Date: in.Date, Reading: in.Reading,
		ServiceCost: visitAsCost(h.Payer, h.CostKind, h.PriceCurrency, h.TotalMinor)}
	w, err := r.planVisit(ctx, tx, gid, itemID, uuid.Nil, visit, h.CurrencyExponent, now, false)
	if err != nil {
		return uuid.Nil, err
	}
	parent := serviceParent{history: &id}
	if err := checkReconciledStockDay(ctx, tx, gid, parent, in.Date); err != nil {
		return uuid.Nil, err
	}
	w.in.ProviderID, w.providerName = h.ProviderID, h.ProviderName
	entryID, err := w.writeEntry(ctx, tx, now)
	if err != nil {
		return uuid.Nil, err
	}
	visitID := uuid.New()
	if err := w.create(ctx, tx, visitID, entryID); err != nil {
		return uuid.Nil, err
	}
	if err := checkInstallationLineBounds(ctx, tx.Client(), in.Date, in.Date, parent.lines()); err != nil {
		return uuid.Nil, err
	}
	if err := checkComponentServiceDates(ctx, tx.Client(), gid, itemID, in.Date, in.Date, false, parent.lines()); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.ServiceLine.Update().Where(parent.lines()).ClearHistoricalEventID().SetVisitID(visitID).Save(ctx); err != nil {
		return uuid.Nil, err
	}
	if err := checkWheelMeasurementLines(ctx, tx.Client(), gid, (serviceParent{visit: &visitID}).lines()); err != nil {
		return uuid.Nil, err
	}
	return visitID, tx.HistoricalEvent.UpdateOneID(id).SetReconciledVisitID(visitID).AddRevision(1).Exec(ctx)
}

func (r *GarageRepository) UndoServiceReconciliation(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, revision int) (uuid.UUID, error) {
	h, err := historyByID(tx.Client(), gid, itemID, id).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(h.Revision, revision); err != nil {
		return uuid.Nil, err
	}
	if h.ReconciledVisitID == nil {
		return uuid.Nil, ErrServiceRevision
	}
	v, err := visitByID(tx.Client(), gid, itemID, *h.ReconciledVisitID).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	p := serviceParent{visit: h.ReconciledVisitID}
	if _, err := tx.ServiceLine.Update().Where(p.lines()).ClearVisitID().SetHistoricalEventID(id).Save(ctx); err != nil {
		return uuid.Nil, err
	}
	if err := tx.HistoricalEvent.UpdateOneID(id).ClearReconciledVisitID().AddRevision(1).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, tx.MaintenanceEntry.DeleteOneID(v.EntryID).Exec(ctx)
}

func (r *GarageRepository) DeleteHistoricalService(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, revision int, now time.Time) (uuid.UUID, error) {
	if _, err := existingHistorical(ctx, tx.Client(), gid, itemID, id, revision); err != nil {
		return uuid.Nil, err
	}
	if err := deleteServiceLineEffects(ctx, tx, gid, now, serviceParent{history: &id}); err != nil {
		return uuid.Nil, err
	}
	return id, tx.HistoricalEvent.DeleteOneID(id).Exec(ctx)
}
