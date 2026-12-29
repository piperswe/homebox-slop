package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissuevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func serviceItem(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (*ent.Entity, error) {
	item, err := usageItem(ctx, db, gid, itemID)
	if err != nil {
		return nil, err
	}
	if !meterEligible(item) {
		return nil, ErrGarageIdentity
	}
	return item, requirePhysicalItem(ctx, db, gid, itemID)
}

func visitByID(db *ent.Client, gid, itemID, id uuid.UUID) *ent.ServiceVisitQuery {
	return db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(itemID), servicevisit.ID(id))
}

func visitAsCost(payer, kind string, currency *string, amount *int64) garage.ServiceCost {
	out := garage.ServiceCost{Payer: payer, CostKind: kind, TotalMinor: amount}
	if currency != nil {
		out.Currency = *currency
	}
	return out
}

func visitStoredCost(row *ent.ServiceVisit) garage.ServiceCost {
	out := visitAsCost(row.Payer, row.CostKind, row.PriceCurrency, row.TotalMinor)
	if row.TransactionCurrency != nil {
		out.Currency = *row.TransactionCurrency
	}
	if row.ConvertedMinor != nil && row.PriceCurrency != nil {
		out.Converted = &garage.CostAmount{Currency: *row.PriceCurrency, Minor: *row.ConvertedMinor, Exponent: row.ConvertedExponent}
		out.ConversionSource = row.ConversionSource
	}
	return out
}

func serviceDay(zone string, now time.Time) (string, error) {
	location, err := time.LoadLocation(zone)
	if err != nil {
		return "", err
	}
	return now.In(location).Format(time.DateOnly), nil
}

func checkVisitDate(item *ent.Entity, day, today string) error {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil || !garage.HasInventoryDate(date) || day > today {
		return fmt.Errorf("%w: enter a completed date from year 0100 through today", garage.ErrServiceInput)
	}
	if dispositionLastDay(item) != "" && day > dispositionLastDay(item) {
		return fmt.Errorf("%w: the visit date follows the item's sale date", garage.ErrServiceInput)
	}
	return nil
}

type visitWrite struct {
	group            *ent.Group
	item             *ent.Entity
	in               ServiceVisitInput
	old              *ent.ServiceVisit
	providerName     string
	readingID        *uuid.UUID
	exponent         int
	appointmentEntry uuid.UUID
}

func (r *GarageRepository) ApplyServiceVisit(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceVisitInput, exponent int, settings ServicePartSettings, now time.Time) (uuid.UUID, error) {
	effects := &serviceVisitEffects{settings: settings}
	result, err := r.applyServiceVisit(ctx, tx, gid, itemID, id, in, exponent, now, false, effects)
	if err != nil {
		return uuid.Nil, err
	}
	return result, effects.apply(ctx, r, tx, gid, now)
}

func (r *GarageRepository) applyServiceVisit(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceVisitInput, exponent int, now time.Time, invoiceEdit bool, effects *serviceVisitEffects) (uuid.UUID, error) {
	w, err := r.planVisit(ctx, tx, gid, itemID, id, in, exponent, now, invoiceEdit)
	if err != nil {
		return uuid.Nil, err
	}
	return writePlannedVisit(ctx, tx, gid, itemID, id, w, effects, now)
}

func writePlannedVisit(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, w visitWrite, effects *serviceVisitEffects, now time.Time) (uuid.UUID, error) {
	entry, err := w.writeEntry(ctx, tx, now)
	if err != nil {
		return uuid.Nil, err
	}
	if w.old == nil {
		id = uuid.New()
		err = w.create(ctx, tx, id, entry)
	} else {
		err = w.update(ctx, tx)
	}
	if err != nil {
		return uuid.Nil, err
	}
	parent := serviceParent{visit: &id}
	if err := effects.stock.capture(ctx, tx, gid, parent); err != nil {
		return uuid.Nil, err
	}
	if w.old != nil {
		if err := checkInstallationLineBounds(ctx, tx.Client(), w.in.Date, w.in.Date, parent.lines()); err != nil {
			return uuid.Nil, err
		}
	}
	if err := writeServiceLines(ctx, tx, gid, itemID, parent, w.in.Lines, w.in.TotalMinor, w.in.ReplaceReceiptLines); err != nil {
		return uuid.Nil, err
	}
	dateChanged := w.old != nil && w.in.Date != types.DateFromDBTime(w.old.Edges.Entry.Date).String()
	if w.old != nil {
		unchangedEvidence := !dateChanged && optionalID(w.old.ReadingID) == optionalID(w.readingID)
		if err := checkComponentServiceDates(ctx, tx.Client(), gid, itemID, w.in.Date, w.in.Date, unchangedEvidence, parent.lines()); err != nil {
			return uuid.Nil, err
		}
		if err := checkWheelMeasurementLines(ctx, tx.Client(), gid, parent.lines()); err != nil {
			return uuid.Nil, err
		}
	}
	if w.old != nil && (dateChanged || w.in.Title != w.old.Edges.Entry.Name) {
		// Keep repair history current while the visit exists. If it is deleted,
		// the last corrected title and date remain on the timeline.
		if err := tx.GarageIssueVisit.Update().Where(garageissuevisit.VisitIDEQ(id)).
			SetDate(w.in.Date).SetTitle(w.in.Title).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	if err := effects.stock.add(ctx, tx, parent, w.in.Lines, w.in.Date, dateChanged); err != nil {
		return uuid.Nil, err
	}
	if err := effects.addParts(ctx, tx, gid, itemID, parent, w.in.Date, w.in.Date, w.in.Lines, now); err != nil {
		return uuid.Nil, err
	}
	if err := writeServiceEvidence(ctx, tx, gid, parent, w.in.Evidence); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *GarageRepository) planVisit(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceVisitInput, exponent int, now time.Time, invoiceEdit bool) (visitWrite, error) {
	w := visitWrite{in: in, exponent: exponent}
	var err error
	w.group, err = tx.Group.Get(ctx, gid)
	if err != nil {
		return w, err
	}
	w.item, err = serviceItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return w, err
	}
	var oldProvider *uuid.UUID
	var oldName string
	if id != uuid.Nil {
		w.old, err = visitByID(tx.Client(), gid, itemID, id).WithEntry().Only(ctx)
		if err != nil {
			return w, err
		}
		if err := checkVisitMutation(ctx, tx.Client(), w.old, invoiceEdit); err != nil {
			return w, err
		}
		if err := checkServiceRevision(w.old.Revision, in.ExpectedRevision); err != nil {
			return w, err
		}
		oldProvider, oldName = w.old.ProviderID, w.old.ProviderName
	} else if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
		return w, err
	}
	if w.old != nil && in.EditFields != nil {
		if err := w.retainVisitFields(ctx, tx.Client()); err != nil {
			return w, err
		}
		in = w.in
	}

	if !garage.ServiceText(in.Title, 255, true) || !garage.ServiceText(in.Notes, 2500, false) ||
		!garage.ServiceText(in.InvoiceNumber, 200, false) || (id != uuid.Nil && in.LegacyEntryID != nil) {
		return w, garage.ErrServiceInput
	}
	today, err := serviceDay(w.group.GarageTimeZone, now)
	if err != nil {
		return w, err
	}
	if w.old == nil || in.Date != types.DateFromDBTime(w.old.Edges.Entry.Date).String() {
		if err := checkVisitDate(w.item, in.Date, today); err != nil {
			return w, err
		}
	}
	if err := in.ValidateTransaction(w.group.Currency); err != nil {
		return w, err
	}
	if in.TotalMinor == nil {
		w.exponent = 0
	} else if w.old != nil && w.old.TotalMinor != nil && !invoiceEdit && visitStoredCost(w.old).Currency == in.Currency {
		w.exponent = w.old.CurrencyExponent
	}
	if err := garage.ValidateCurrencyExponent(in.Currency, w.exponent); err != nil {
		return w, err
	}
	w.providerName, err = serviceProviderName(ctx, tx.Client(), gid, in.ProviderID, oldProvider, oldName)
	if err != nil {
		return w, err
	}
	w.readingID, err = visitReading(ctx, tx, gid, itemID, in.Date, in.Reading, now)
	return w, err
}

func (w *visitWrite) retainVisitFields(ctx context.Context, db *ent.Client) error {
	in, old := &w.in, w.old
	fields := in.EditFields
	if !fields["title"] {
		in.Title = old.Edges.Entry.Name
	}
	if !fields["notes"] {
		in.Notes = old.Edges.Entry.Description
	}
	if !fields["date"] {
		in.Date = types.DateFromDBTime(old.Edges.Entry.Date).String()
	}
	if !fields["providerId"] {
		in.ProviderID = old.ProviderID
	}
	if !fields["invoiceNumber"] {
		in.InvoiceNumber = old.InvoiceNumber
	}
	if !fields["reading"] && old.ReadingID != nil {
		in.Reading = &VisitReading{ReadingID: old.ReadingID}
	}
	if err := w.retainVisitCost(fields); err != nil {
		return err
	}
	parent := serviceParent{visit: &old.ID}
	if !fields["lines"] {
		lines, err := readServiceLines(ctx, db, parent)
		if err != nil {
			return err
		}
		for _, line := range lines {
			retained := line.ServiceLineInput
			retained.LineID = &line.ID
			in.Lines = append(in.Lines, retained)
		}
	}
	if !fields["evidence"] {
		var err error
		in.Evidence, err = readServiceEvidence(ctx, db, parent)
		return err
	}
	return nil
}

func (w *visitWrite) retainVisitCost(fields map[string]bool) error {
	in, old := &w.in, w.old
	if fields["costKind"] || fields["currency"] || fields["totalMinor"] || fields["converted"] || fields["conversionSource"] {
		if !fields["costKind"] {
			return fmt.Errorf("%w: include the cost kind when changing the amount", garage.ErrServiceInput)
		}
	} else {
		payer := in.Payer
		in.ServiceCost = visitStoredCost(old)
		w.exponent = old.CurrencyExponent
		in.Payer = payer
	}
	if !fields["payer"] {
		in.Payer = old.Payer
	}
	return nil
}

func (w visitWrite) writeEntry(ctx context.Context, tx *ent.Tx, now time.Time) (uuid.UUID, error) {
	in := w.in
	date := types.DateFromString(in.Date).Time()
	cost := in.LegacyCostIn(w.group.Currency, w.exponent)
	if w.appointmentEntry != uuid.Nil {
		return w.appointmentEntry, tx.MaintenanceEntry.UpdateOneID(w.appointmentEntry).
			SetDate(date).SetName(in.Title).SetDescription(in.Notes).SetCost(cost).Exec(ctx)
	}
	if w.old == nil && in.LegacyEntryID == nil {
		id := uuid.New()
		err := tx.MaintenanceEntry.Create().SetID(id).SetEntityID(w.item.ID).
			SetDate(date).SetName(in.Title).SetDescription(in.Notes).SetCost(cost).Exec(ctx)
		return id, err
	}
	if w.old != nil {
		id := w.old.EntryID
		return id, tx.MaintenanceEntry.UpdateOneID(id).SetDate(date).SetName(in.Title).
			SetDescription(in.Notes).SetCost(cost).Exec(ctx)
	}
	id := *in.LegacyEntryID
	row, err := tx.MaintenanceEntry.Query().Where(maintenanceentry.ID(id), maintenanceentry.EntityID(w.item.ID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := requireLegacyMaintenance(ctx, tx.Client(), id); err != nil {
		return uuid.Nil, err
	}
	today, err := serviceDay(w.group.GarageTimeZone, now)
	if err != nil {
		return uuid.Nil, err
	}
	day := types.DateFromDBTime(row.Date).String()
	if (day == "" || day > today || day != in.Date) && !in.ConfirmLegacyDate {
		return uuid.Nil, fmt.Errorf("%w: confirm the actual completed date for this entry", ErrServiceRevision)
	}
	return id, tx.MaintenanceEntry.UpdateOneID(id).SetDate(date).SetName(in.Title).
		SetDescription(in.Notes).SetCost(cost).Exec(ctx)
}

func (w visitWrite) create(ctx context.Context, tx *ent.Tx, id, entry uuid.UUID) error {
	in := w.in
	q := tx.ServiceVisit.Create().SetID(id).SetEntityID(w.item.ID).SetGroupID(w.group.ID).SetEntryID(entry).
		SetNillableProviderID(in.ProviderID).SetProviderName(w.providerName).SetInvoiceNumber(in.InvoiceNumber).
		SetNillableReadingID(w.readingID).SetPayer(in.Payer).SetCostKind(in.CostKind).SetCurrencyExponent(w.exponent).
		SetNillableTotalMinor(in.TotalMinor)
	if in.TotalMinor != nil {
		q.SetPriceCurrency(w.group.Currency)
		if in.Currency != w.group.Currency {
			q.SetTransactionCurrency(in.Currency)
		}
	}
	if in.Converted != nil {
		q.SetConvertedMinor(in.Converted.Minor).SetConvertedExponent(in.Converted.Exponent).SetConversionSource(in.ConversionSource)
	}
	return q.Exec(ctx)
}

func (w visitWrite) update(ctx context.Context, tx *ent.Tx) error {
	in := w.in
	q := tx.ServiceVisit.UpdateOneID(w.old.ID).SetProviderName(w.providerName).SetInvoiceNumber(in.InvoiceNumber).
		SetPayer(in.Payer).SetCostKind(in.CostKind).SetCurrencyExponent(w.exponent).AddRevision(1)
	if in.ProviderID != nil {
		q.SetProviderID(*in.ProviderID)
	} else {
		q.ClearProviderID()
	}
	if w.readingID != nil {
		q.SetReadingID(*w.readingID)
	} else {
		q.ClearReadingID()
	}
	if in.TotalMinor != nil {
		q.SetPriceCurrency(w.group.Currency).SetTotalMinor(*in.TotalMinor)
	} else {
		q.ClearPriceCurrency().ClearTotalMinor()
	}
	if in.TotalMinor != nil && in.Currency != w.group.Currency {
		q.SetTransactionCurrency(in.Currency)
	} else {
		q.ClearTransactionCurrency()
	}
	if in.Converted != nil {
		q.SetConvertedMinor(in.Converted.Minor).SetConvertedExponent(in.Converted.Exponent).SetConversionSource(in.ConversionSource)
	} else {
		q.ClearConvertedMinor().SetConvertedExponent(0).SetConversionSource("")
	}
	return q.Exec(ctx)
}

func requireLegacyMaintenance(ctx context.Context, db *ent.Client, entryID uuid.UUID) error {
	found, err := db.ServiceVisit.Query().Where(servicevisit.EntryID(entryID)).Exist(ctx)
	if found {
		return ErrStructuredMaintenance
	}
	if err != nil {
		return err
	}
	booked, err := db.ServiceAppointment.Query().Where(serviceappointment.EntryID(entryID)).Exist(ctx)
	if booked {
		return ErrBookedMaintenance
	}
	return err
}

func checkVisitMutation(ctx context.Context, db *ent.Client, visit *ent.ServiceVisit, invoiceEdit bool) error {
	if !invoiceEdit {
		allocated, err := db.InvoiceAllocation.Query().Where(invoiceallocation.VisitID(visit.ID)).Exist(ctx)
		if err != nil {
			return err
		}
		if allocated {
			return ErrServiceInvoice
		}
	}
	source, err := db.HistoricalEvent.Query().Where(historicalevent.ReconciledVisitID(visit.ID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if source != nil {
		return fmt.Errorf("%w: historical record %s", ErrServiceReconciled, source.ID)
	}
	return nil
}

func (r *GarageRepository) DeleteServiceVisit(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, revision int, now time.Time) (uuid.UUID, error) {
	visit, err := visitByID(tx.Client(), gid, itemID, id).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(visit.Revision, revision); err != nil {
		return uuid.Nil, err
	}
	if err := checkVisitMutation(ctx, tx.Client(), visit, false); err != nil {
		return uuid.Nil, err
	}
	if err := deleteServiceLineEffects(ctx, tx, gid, now, serviceParent{visit: &id}); err != nil {
		return uuid.Nil, err
	}
	return id, tx.MaintenanceEntry.DeleteOneID(visit.EntryID).Exec(ctx)
}

func (r *GarageRepository) PreviewServiceVisit(ctx context.Context, gid, itemID, id uuid.UUID, in ServiceVisitInput, exponent int, settings ServicePartSettings, now time.Time) (ServiceVisit, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ServiceVisit{}, err
	}
	defer func() { _ = tx.Rollback() }()
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ServiceVisit{}, err
	}
	if !g.GarageEnabled {
		return ServiceVisit{}, ErrGarageDisabled
	}
	id, err = r.ApplyServiceVisit(ctx, tx, gid, itemID, id, in, exponent, settings, now)
	if err != nil {
		return ServiceVisit{}, err
	}
	return serviceVisitView(ctx, tx.Client(), gid, itemID, id, true)
}
