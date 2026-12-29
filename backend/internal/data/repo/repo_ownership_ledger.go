package repo

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const ownershipSourceLimit = 30_000

var errOwnershipSourceLimit = fmt.Errorf("%w: this report exceeds the supported history size", garage.ErrOwnershipCost)

type ownershipScope struct {
	group *ent.Group
	item  *ent.Entity
	today string
}

func (s ownershipScope) items() predicate.Entity {
	pred := entity.HasGroupWith(group.ID(s.group.ID))
	if s.item != nil {
		return entity.And(pred, entity.ID(s.item.ID))
	}
	return entity.And(pred, entity.HasVehicleProfile())
}

func (s ownershipScope) visits() predicate.ServiceVisit {
	return servicevisit.And(servicevisit.GroupID(s.group.ID), servicevisit.HasEntityWith(s.items()),
		servicevisit.HasEntryWith(completedMaintenance(types.DateFromString(s.today).Time())))
}

func (s ownershipScope) historical() predicate.HistoricalEvent {
	return historicalevent.And(historicalevent.GroupID(s.group.ID), historicalevent.HasEntityWith(s.items()),
		historicalevent.ReconciledVisitIDIsNil(), historicalevent.Payer("current_owner"),
		historicalevent.Or(historicalevent.DateFrom(""), historicalevent.DateFromLTE(s.today)))
}

func (s ownershipScope) collect(ctx context.Context, db *ent.Client, exponent int) (garage.CostLedger, error) {
	var ledger garage.CostLedger
	if err := s.expenses(ctx, db, &ledger); err != nil {
		return ledger, err
	}
	if err := s.serviceCosts(ctx, db, &ledger); err != nil {
		return ledger, err
	}
	return ledger, s.legacyCosts(ctx, db, &ledger, exponent)
}

func (s ownershipScope) expenses(ctx context.Context, db *ent.Client, ledger *garage.CostLedger) error {
	rows, err := db.GarageExpense.Query().Where(garageexpense.GroupID(s.group.ID), garageexpense.HasEntityWith(s.items()),
		garageexpense.DateLTE(s.today)).Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	for _, row := range rows {
		if err := validateStoredExpenseConversion(row, s.group.Currency); err != nil {
			return err
		}
		category := garage.CostCategory(row.Category)
		event := garage.CostEvent{CostEventKey: garage.CostEventKey{Source: garage.CostExpenseSource, ID: row.ID}, ItemID: row.EntityID, ProjectID: row.ProjectID, VisitID: row.CreditVisitID,
			Date: row.Date, DateTo: row.Date, Title: row.Title, Credit: row.Kind == garage.ExpenseCredit,
			Portions: []garage.CostPortion{{Category: category, Amount: costAmount(row.AmountMinor, row.Currency, row.CurrencyExponent)}}}
		if row.ConvertedMinor != nil {
			event.Converted = []garage.CostPortion{{Category: category, Amount: costAmount(row.ConvertedMinor, *row.CollectionCurrency, row.ConvertedExponent)}}
		}
		ledger.Record(event)
	}
	return nil
}

// A converted amount must identify the collection currency; do not guess
// which denomination applied to an incomplete historical record.
func validateStoredExpenseConversion(row *ent.GarageExpense, collectionCurrency string) error {
	if row.ConvertedMinor != nil && (row.CollectionCurrency == nil || *row.CollectionCurrency != collectionCurrency) {
		return fmt.Errorf("%w: stored expense conversion has an incomplete or mismatched collection currency", garage.ErrOwnershipCost)
	}
	return nil
}

func (s ownershipScope) serviceCosts(ctx context.Context, db *ent.Client, ledger *garage.CostLedger) error {
	lines, err := db.ServiceLine.Query().Where(serviceline.Or(serviceline.HasVisitWith(s.visits(), servicevisit.Payer("current_owner")),
		serviceline.HasHistoricalEventWith(s.historical())),
		serviceline.Or(serviceline.Not(serviceline.OperationKeyHasPrefix(garage.ReceiptPrefix)), serviceline.AmountMinorNotNil()),
	).Order(ent.Asc(serviceline.FieldLineOrder)).Limit(ownershipSourceLimit*10 + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(lines) > ownershipSourceLimit*10 {
		return errOwnershipSourceLimit
	}
	lines, err = loadOwnershipReceiptParents(ctx, db, lines)
	if err != nil {
		return err
	}
	byOwner := make(map[uuid.UUID][]*ent.ServiceLine)
	for _, line := range lines {
		owner := line.VisitID
		if owner == nil {
			owner = line.HistoricalEventID
		}
		byOwner[*owner] = append(byOwner[*owner], line)
	}
	if err := s.visitsCosts(ctx, db, ledger, byOwner); err != nil {
		return err
	}
	return s.historicalCosts(ctx, db, ledger, byOwner)
}

// The main query skips unpriced receipt rows. Load just the ones that can
// connect a priced row to the operation that determines its cost category.
func loadOwnershipReceiptParents(ctx context.Context, db *ent.Client, lines []*ent.ServiceLine) ([]*ent.ServiceLine, error) {
	type owner struct{ visit, history uuid.UUID }
	lineOwner := func(line *ent.ServiceLine) owner {
		return owner{visit: optionalID(line.VisitID), history: optionalID(line.HistoricalEventID)}
	}
	seen := make(map[uuid.UUID]bool, len(lines))
	var frontier []*ent.ServiceLine
	for _, line := range lines {
		seen[line.ID] = true
		if garage.IsReceiptDetail(line.OperationKey) && line.RelatedLineID != nil {
			frontier = append(frontier, line)
		}
	}
	for range maxReceiptRelationshipDepth {
		targets := make(map[uuid.UUID]owner)
		for _, line := range frontier {
			if id := line.RelatedLineID; id != nil && !seen[*id] {
				targets[*id] = lineOwner(line)
			}
		}
		if len(targets) == 0 {
			break
		}
		ids := make([]uuid.UUID, 0, len(targets))
		for id := range targets {
			ids = append(ids, id)
			seen[id] = true
		}
		frontier = nil
		for batch := range slices.Chunk(ids, 500) {
			rows, err := db.ServiceLine.Query().Where(serviceline.IDIn(batch...),
				serviceline.OperationKeyHasPrefix(garage.ReceiptPrefix), serviceline.AmountMinorIsNil()).
				Select(serviceline.FieldID, serviceline.FieldVisitID, serviceline.FieldHistoricalEventID,
					serviceline.FieldOperationKey, serviceline.FieldRelatedLineID).All(ctx)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				if targets[row.ID] == lineOwner(row) {
					frontier = append(frontier, row)
				}
			}
		}
		lines = append(lines, frontier...)
	}
	return lines, nil
}

func (s ownershipScope) visitsCosts(ctx context.Context, db *ent.Client, ledger *garage.CostLedger, lines map[uuid.UUID][]*ent.ServiceLine) error {
	visits := s.visits()
	rows, err := db.ServiceVisit.Query().Where(visits, servicevisit.Payer("current_owner")).WithEntry().Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	allocations, err := db.InvoiceAllocation.Query().Where(invoiceallocation.HasVisitWith(visits, servicevisit.Payer("current_owner"))).All(ctx)
	if err != nil {
		return err
	}
	byVisit := make(map[uuid.UUID]*ent.InvoiceAllocation, len(allocations))
	for _, allocation := range allocations {
		byVisit[allocation.VisitID] = allocation
	}
	for _, row := range rows {
		cost := visitStoredCost(row)
		if cost.CostKind == "estimate" {
			continue
		}
		day := types.DateFromDBTime(row.Edges.Entry.Date).String()
		key := garage.CostEventKey{Source: garage.CostVisitSource, ID: row.ID}
		if allocation := byVisit[row.ID]; allocation != nil {
			key = garage.CostEventKey{Source: garage.CostAllocationSource, ID: allocation.ID}
			cost.TotalMinor = &allocation.AmountMinor
		}
		event := serviceCostEvent(cost, row.CurrencyExponent, key, row.EntityID, day, day, row.Edges.Entry.Name, lines[row.ID])
		event.VisitID = &row.ID
		event.LegacyOmitted = cost.CountsAsSpend() && row.TransactionCurrency != nil && cost.Converted == nil
		ledger.Record(event)
	}
	return nil
}

func (s ownershipScope) historicalCosts(ctx context.Context, db *ent.Client, ledger *garage.CostLedger, lines map[uuid.UUID][]*ent.ServiceLine) error {
	rows, err := db.HistoricalEvent.Query().Where(s.historical()).Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	for _, row := range rows {
		cost := visitAsCost(row.Payer, row.CostKind, row.PriceCurrency, row.TotalMinor)
		if cost.CostKind == "estimate" {
			continue
		}
		key := garage.CostEventKey{Source: garage.CostHistorySource, ID: row.ID}
		ledger.Record(serviceCostEvent(cost, row.CurrencyExponent, key, row.EntityID, row.DateFrom, row.DateTo, row.Title, lines[row.ID]))
	}
	return nil
}

func (s ownershipScope) legacyCosts(ctx context.Context, db *ent.Client, ledger *garage.CostLedger, exponent int) error {
	rows, err := db.MaintenanceEntry.Query().Where(maintenanceentry.HasEntityWith(s.items()), completedMaintenance(types.DateFromString(s.today).Time()),
		withoutStructuredCostVisit).
		Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	for _, row := range rows {
		day := types.DateFromDBTime(row.Date).String()
		var amount *garage.CostAmount
		if spend := maintenanceInventorySpend(row, true); spend != nil {
			amount = garage.InventoryAmount(*spend, s.group.Currency, exponent, true)
		}
		ledger.Record(garage.CostEvent{CostEventKey: garage.CostEventKey{Source: garage.CostLegacySource, ID: row.ID},
			ItemID: row.EntityID, Date: day, DateTo: day, Title: row.Name, Portions: []garage.CostPortion{{Category: garage.CostLegacy, Amount: amount}}})
	}
	return nil
}

func withoutStructuredCostVisit(sel *sql.Selector) {
	visits := sql.Table(servicevisit.Table)
	sel.Where(sql.NotExists(sql.Select(visits.C(servicevisit.FieldID)).From(visits).
		Where(sql.ColumnsEQ(visits.C(servicevisit.FieldEntryID), sel.C(maintenanceentry.FieldID)))))
}

func costAmount(amount *int64, currency string, exponent int) *garage.CostAmount {
	if amount == nil {
		return nil
	}
	return &garage.CostAmount{Currency: currency, Exponent: exponent, Minor: *amount}
}

func serviceCostEvent(cost garage.ServiceCost, exponent int, key garage.CostEventKey, itemID uuid.UUID,
	day, end, title string, lines []*ent.ServiceLine) garage.CostEvent {
	var total *garage.CostAmount
	if cost.CountsAsSpend() {
		total = costAmount(cost.TotalMinor, cost.Currency, exponent)
	}
	portions := make([]garage.CostPortion, 0, len(lines))
	work := make([]garage.CostPortion, 0, len(lines))
	categories := make(map[uuid.UUID]garage.CostCategory, len(lines))
	related := make(map[uuid.UUID]*uuid.UUID)
	for _, line := range lines {
		if garage.IsReceiptDetail(line.OperationKey) {
			related[line.ID] = line.RelatedLineID
			continue
		}
		category := ownershipServiceCategory(line)
		categories[line.ID] = category
		work = append(work, garage.CostPortion{Category: category})
	}
	fallback := garage.ServiceCostFallback(work)
	for _, line := range lines {
		category := categories[line.ID]
		if garage.IsReceiptDetail(line.OperationKey) {
			if line.AmountMinor == nil {
				continue
			}
			category = fallback
			parent := line.RelatedLineID
			for range maxReceiptRelationshipDepth {
				if parent == nil {
					break
				}
				if inherited := categories[*parent]; inherited != "" {
					category = inherited
					break
				}
				parent = related[*parent]
			}
		}
		portions = append(portions, garage.CostPortion{Category: category, Amount: costAmount(line.AmountMinor, cost.Currency, exponent)})
	}
	out := garage.CostEvent{CostEventKey: key, ItemID: itemID, Date: day, DateTo: end, Title: title,
		Portions: garage.ServiceCostPortionsWithFallback(total, portions, fallback)}
	if total != nil && cost.Converted != nil {
		out.Converted = garage.ConvertCostPortions(out.Portions, *total, *cost.Converted)
	}
	return out
}

func ownershipServiceCategory(line *ent.ServiceLine) garage.CostCategory {
	if (line.OperationKey == "registration.record" && line.Effect == "registration_recorded") ||
		(line.OperationKey == "registration.service" && line.Effect == "registration_renewed") {
		return garage.CostRegistration
	}
	if line.Category == "detailing" {
		return garage.CostMaintenance
	}
	if slices.Contains([]string{"repair", "repairs"}, line.Category) || line.Action == "repair" {
		return garage.CostRepair
	}
	if slices.Contains([]string{"modification", "modifications"}, line.Category) || line.Action == "modify" {
		return garage.CostModification
	}
	if line.Category == "consumables" {
		return garage.CostConsumables
	}
	return garage.CostMaintenance
}
