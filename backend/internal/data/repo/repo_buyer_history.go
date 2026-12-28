package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const buyerHistoryMaxRows = 1500

var errBuyerHistoryRetainedLimit = fmt.Errorf("%w: exclude retained parts to export the remaining buyer history", garage.ErrOwnershipCost)

var errBuyerHistoryRowLimit = fmt.Errorf("%w: choose a shorter date range for the buyer history", garage.ErrOwnershipCost)

func (r *GarageRepository) BuyerHistory(ctx context.Context, gid, itemID uuid.UUID, fields garage.BuyerHistorySelection, now time.Time) (garage.BuyerHistoryInput, []*ent.Attachment, error) {
	var out garage.BuyerHistoryInput
	if err := fields.Validate(); err != nil {
		return out, nil, err
	}
	if err := validateBuyerAttachmentIDs(fields.AttachmentIDs); err != nil {
		return out, nil, err
	}
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return out, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	item, err := vehicleItem(ctx, db, gid, itemID)
	if err != nil {
		return out, nil, err
	}
	if !meterEligible(item) {
		return out, nil, ErrGarageIdentity
	}
	if fields.Identity {
		out.Vehicle.Make, out.Vehicle.Model = item.Manufacturer, item.ModelNumber
	}
	if fields.Identifiers {
		out.Vehicle.Serial = item.SerialNumber
	}
	if profile := item.Edges.VehicleProfile; profile != nil {
		if fields.Identity {
			out.Vehicle.ModelYear = profile.ModelYear
		}
		if fields.Identifiers {
			out.Vehicle.VIN, out.Vehicle.Frame = profile.Vin, profile.FrameNumber
		}
	}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return out, nil, err
	}
	out.Entries, err = buyerServiceEntries(ctx, db, gid, itemID, fields, today)
	if err != nil {
		return out, nil, err
	}
	parts, err := buyerPartsEntries(ctx, db, gid, itemID, fields, today, ownershipSaleDay(item))
	if err != nil {
		return out, nil, err
	}
	provenance, err := buyerProvenanceEntries(ctx, db, gid, itemID, fields)
	if err != nil {
		return out, nil, err
	}
	var projects []garage.BuyerHistoryEntry
	if fields.Build {
		projects, err = buyerRestorationEntries(ctx, db, itemID, fields.CostPeriod, today)
		if err != nil {
			return out, nil, err
		}
	}
	if len(out.Entries)+len(parts)+len(provenance)+len(projects) > buyerHistoryMaxRows {
		retained := 0
		for _, entry := range parts {
			if entry.Kind == "retained_part" {
				retained++
			}
		}
		if retained >= buyerHistoryMaxRows {
			return out, nil, errBuyerHistoryRetainedLimit
		}
		return out, nil, errBuyerHistoryRowLimit
	}
	out.Entries = append(out.Entries, parts...)
	out.Entries = append(out.Entries, provenance...)
	out.Entries = append(out.Entries, projects...)
	files, err := buyerHistoryOriginals(ctx, db, gid, itemID, fields.AttachmentIDs)
	return out, files, err
}

func buyerServiceEntries(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, fields garage.BuyerHistorySelection, today string) ([]garage.BuyerHistoryEntry, error) {
	visits := db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(itemID),
		servicevisit.HasEntryWith(completedMaintenance(types.DateFromString(today).Time()))).
		WithEntry().Order(ent.Asc(servicevisit.FieldID))
	history := db.HistoricalEvent.Query().Where(historicalevent.GroupID(gid), historicalevent.EntityID(itemID), historicalevent.ReconciledVisitIDIsNil(),
		historicalevent.Or(historicalevent.DateFrom(""), historicalevent.DateFromLTE(today))).
		Order(ent.Asc(historicalevent.FieldID))
	legacy := db.MaintenanceEntry.Query().Where(maintenanceentry.EntityID(itemID), completedMaintenance(types.DateFromString(today).Time()),
		withoutStructuredCostVisit).Order(ent.Asc(maintenanceentry.FieldID))
	if fields.From != "" {
		filter := maintenanceentry.DateGTE(types.DateFromString(fields.From).Time())
		visits.Where(servicevisit.HasEntryWith(filter))
		legacy.Where(filter)
		history.Where(historicalevent.DateFromGTE(fields.From))
	}
	if fields.To != "" {
		filter := maintenanceentry.DateLTE(types.DateFromString(fields.To).Time())
		visits.Where(servicevisit.HasEntryWith(filter))
		legacy.Where(filter)
		history.Where(historicalevent.DateToNEQ(""), historicalevent.DateToLTE(fields.To))
	}
	if fields.Reading {
		visits.WithReading()
	}
	vrows, err := visits.Limit(buyerHistoryMaxRows + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	hrows, err := history.Limit(buyerHistoryMaxRows + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	lrows, err := legacy.Limit(buyerHistoryMaxRows + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(vrows)+len(hrows)+len(lrows) > buyerHistoryMaxRows {
		return nil, errBuyerHistoryRowLimit
	}
	kind, err := serviceVehicleKind(ctx, db, gid, itemID)
	if err != nil {
		return nil, err
	}
	entries, err := combineBuyerServiceEntries(ctx, db, kind, vrows, hrows)
	if err != nil {
		return nil, err
	}
	for _, row := range lrows {
		day := types.DateFromDBTime(row.Date).String()
		entries = append(entries, garage.BuyerHistoryEntry{Kind: "legacy", Date: day, DateTo: day, Title: row.Name, Notes: row.Description})
	}
	return entries, nil
}

func combineBuyerServiceEntries(ctx context.Context, db *ent.Client, kind string, visits []*ent.ServiceVisit, recorded []*ent.HistoricalEvent) ([]garage.BuyerHistoryEntry, error) {
	entries := make([]garage.BuyerHistoryEntry, 0, len(visits)+len(recorded))
	for start := 0; start < len(visits)+len(recorded); start += 300 {
		end := min(start+300, len(visits)+len(recorded))
		batchVisits := visits[min(start, len(visits)):min(end, len(visits))]
		batchHistory := recorded[max(0, start-len(visits)):max(0, end-len(visits))]
		bySource, err := buyerOperationLabels(ctx, db, kind, batchVisits, batchHistory)
		if err != nil {
			return nil, err
		}
		for _, row := range batchVisits {
			day := types.DateFromDBTime(row.Edges.Entry.Date).String()
			entry := garage.BuyerHistoryEntry{Kind: garageVisitKind, Date: day, DateTo: day, Title: row.Edges.Entry.Name,
				Notes: row.Edges.Entry.Description, Provider: row.ProviderName, Operations: bySource[row.ID]}
			if reading := row.Edges.Reading; reading != nil {
				entry.Reading = reading.RawValue + " " + reading.RawUnit
			}
			entries = append(entries, entry)
		}
		for _, row := range batchHistory {
			entry := garage.BuyerHistoryEntry{Kind: "historical", Date: row.DateFrom, DateTo: row.DateTo, Title: row.Title,
				Notes: row.Notes, Provider: row.ProviderName, Operations: bySource[row.ID], Provenance: row.Provenance + " · " + row.Confidence}
			if row.ReportedReading != "" {
				entry.Reading = row.ReportedReading + " " + row.ReadingUnit
			}
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

func buyerOperationLabels(ctx context.Context, db *ent.Client, kind string, visits []*ent.ServiceVisit, history []*ent.HistoricalEvent) (map[uuid.UUID][]string, error) {
	visitIDs := make([]uuid.UUID, 0, len(visits))
	historyIDs := make([]uuid.UUID, 0, len(history))
	for _, row := range visits {
		visitIDs = append(visitIDs, row.ID)
	}
	for _, row := range history {
		historyIDs = append(historyIDs, row.ID)
	}
	lines, err := db.ServiceLine.Query().Where(serviceline.Or(serviceline.VisitIDIn(visitIDs...), serviceline.HistoricalEventIDIn(historyIDs...))).
		Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return nil, err
	}
	labels := make(map[uuid.UUID][]string)
	for _, line := range lines {
		if garage.IsReceiptDetail(line.OperationKey) {
			continue
		}
		id := line.VisitID
		if id == nil {
			id = line.HistoricalEventID
		}
		label := "Custom service operation"
		if operation, ok := garage.BuiltinOperation(line.OperationKey); ok && operation.Revision == line.OperationRevision {
			label = operation.Label
			if display := serviceOperationLabel(operation.Key, operation.Revision, kind).DisplayLabel; display != "" {
				label = display
			}
		}
		labels[*id] = append(labels[*id], label)
	}
	return labels, nil
}
