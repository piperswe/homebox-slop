package repo

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func (r *GarageRepository) ServiceVisit(ctx context.Context, gid, itemID, id uuid.UUID) (ServiceVisit, error) {
	return serviceVisitView(ctx, r.db, gid, itemID, id, true)
}

func serviceVisitView(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, includeEvidence bool) (ServiceVisit, error) {
	row, err := visitByID(db, gid, itemID, id).WithEntry().WithReading(func(q *ent.UsageReadingQuery) { q.WithMeter() }).Only(ctx)
	if err != nil {
		return ServiceVisit{}, err
	}
	out := serviceVisitSummary(row)
	p := serviceParent{visit: &id}
	out.Lines, err = readServiceLines(ctx, db, p)
	if err != nil {
		return out, err
	}
	if err := labelServiceLines(ctx, db, gid, itemID, out.Lines); err != nil {
		return out, err
	}
	if err := populateServiceStock(ctx, db, gid, out.Lines); err != nil {
		return out, err
	}
	if out.TotalMinor != nil {
		unallocated := *out.TotalMinor
		for _, line := range out.Lines {
			if line.AmountMinor != nil {
				unallocated -= *line.AmountMinor
			}
		}
		out.UnallocatedMinor = &unallocated
	}
	return visitRelations(ctx, db, out, includeEvidence)
}

func serviceVisitSummary(row *ent.ServiceVisit) ServiceVisit {
	out := ServiceVisit{ID: row.ID, ItemID: row.EntityID, EntryID: row.EntryID, Revision: row.Revision,
		Title: row.Edges.Entry.Name, Notes: row.Edges.Entry.Description, Date: types.DateFromDBTime(row.Edges.Entry.Date).String(),
		ProviderID: row.ProviderID, ProviderName: row.ProviderName, InvoiceNumber: row.InvoiceNumber,
		ServiceCost:      visitStoredCost(row),
		CurrencyExponent: row.CurrencyExponent, Lines: []ServiceLineView{}, Evidence: []EvidenceLink{}}
	if reading := row.Edges.Reading; reading != nil {
		out.Reading = &ServiceReadingView{ID: reading.ID, MeterID: reading.MeterID, Value: reading.RawValue,
			Unit: reading.RawUnit, Dimension: string(reading.Edges.Meter.Dimension)}
	}
	return out
}

func visitRelations(ctx context.Context, db *ent.Client, out ServiceVisit, includeEvidence bool) (ServiceVisit, error) {
	allocation, err := db.InvoiceAllocation.Query().Where(invoiceallocation.VisitID(out.ID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return out, err
	}
	if allocation != nil {
		out.InvoiceID = &allocation.InvoiceID
	}
	history, err := db.HistoricalEvent.Query().Where(historicalevent.ReconciledVisitID(out.ID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return out, err
	}
	if history != nil {
		out.SourceHistoryID = &history.ID
	}
	if !includeEvidence {
		return out, nil
	}
	out.Evidence, err = readServiceEvidence(ctx, db, serviceParent{visit: &out.ID})
	return out, err
}

func (r *GarageRepository) HistoricalService(ctx context.Context, gid, itemID, id uuid.UUID) (HistoricalService, error) {
	h, err := historyByID(r.db, gid, itemID, id).Only(ctx)
	if err != nil {
		return HistoricalService{}, err
	}
	out := historicalSummary(h)
	p := serviceParent{history: &id}
	out.Lines, err = readServiceLines(ctx, r.db, p)
	if err != nil {
		return out, err
	}
	if err := labelServiceLines(ctx, r.db, gid, itemID, out.Lines); err != nil {
		return out, err
	}
	if err := populateServiceStock(ctx, r.db, gid, out.Lines); err != nil {
		return out, err
	}
	out.Evidence, err = readServiceEvidence(ctx, r.db, p)
	return out, err
}

func historicalSummary(h *ent.HistoricalEvent) HistoricalService {
	return HistoricalService{ID: h.ID, ItemID: h.EntityID, Revision: h.Revision, Title: h.Title, Notes: h.Notes,
		HistoricalDate: garage.HistoricalDate{Precision: h.Precision, DateFrom: h.DateFrom, DateTo: h.DateTo},
		ServiceCost:    visitAsCost(h.Payer, h.CostKind, h.PriceCurrency, h.TotalMinor), CurrencyExponent: h.CurrencyExponent,
		Confidence: h.Confidence, Provenance: h.Provenance, ReportedReading: h.ReportedReading, ReadingUnit: h.ReadingUnit,
		ProviderID: h.ProviderID, ProviderName: h.ProviderName, ReconciledVisitID: h.ReconciledVisitID,
		Lines: []ServiceLineView{}, Evidence: []EvidenceLink{}}
}

type ServiceHistoryPage struct {
	GroupID          uuid.UUID           `json:"groupId"`
	ItemID           uuid.UUID           `json:"itemId"`
	CanWrite         bool                `json:"canWrite"`
	Lifecycle        garage.Lifecycle    `json:"lifecycle"`
	Today            string              `json:"today"`
	TimeZone         string              `json:"timeZone"`
	Currency         string              `json:"currency"`
	CurrencyExponent int                 `json:"currencyExponent"`
	Visits           []ServiceVisit      `json:"visits"`
	Historical       []HistoricalService `json:"historical"`
	NextVisit        *uuid.UUID          `json:"nextVisit,omitempty"      extensions:"x-nullable,x-omitempty"`
	NextHistorical   *uuid.UUID          `json:"nextHistorical,omitempty" extensions:"x-nullable,x-omitempty"`
}

func (r *GarageRepository) ServiceHistory(ctx context.Context, gid, itemID uuid.UUID, visitCursor, historyCursor uuid.UUID, limit int, paused bool, now time.Time) (ServiceHistoryPage, error) {
	// One snapshot, so a record is not paired with the lines of its next revision.
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ServiceHistoryPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return ServiceHistoryPage{}, err
	}
	out := ServiceHistoryPage{GroupID: gid, ItemID: itemID, TimeZone: g.GarageTimeZone, Currency: g.Currency,
		Visits: []ServiceVisit{}, Historical: []HistoricalService{}}
	out.Today, err = serviceDay(out.TimeZone, now)
	if err != nil {
		return out, err
	}
	visits := db.ServiceVisit.Query().Where(servicevisit.GroupID(gid))
	historical := db.HistoricalEvent.Query().Where(historicalevent.GroupID(gid), historicalevent.ReconciledVisitIDIsNil())
	if itemID != uuid.Nil {
		item, err := usageItem(ctx, db, gid, itemID)
		if err != nil {
			return out, err
		}
		out.CanWrite = meterEligible(item) && g.GarageEnabled && !paused
		out.Lifecycle = itemLifecycle(item)
		visits.Where(servicevisit.EntityID(itemID))
		historical.Where(historicalevent.EntityID(itemID))
	}
	if err := applyServiceCursors(ctx, visits, historical, visitCursor, historyCursor); err != nil {
		return out, err
	}
	vrows, err := visits.WithEntry().WithReading(func(q *ent.UsageReadingQuery) { q.WithMeter() }).Order(servicevisit.ByEntryField(maintenanceentry.FieldDate, sql.OrderDesc()),
		ent.Asc(servicevisit.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return out, err
	}
	hrows, err := historical.Order(ent.Desc(historicalevent.FieldDateFrom), ent.Asc(historicalevent.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return out, err
	}

	if len(vrows) > limit {
		vrows = vrows[:limit]
		out.NextVisit = &vrows[limit-1].ID
	}
	if len(hrows) > limit {
		hrows = hrows[:limit]
		out.NextHistorical = &hrows[limit-1].ID
	}
	return visitHistoryLines(ctx, db, out, vrows, hrows)
}

// An all-ones cursor means the client has exhausted one of the two series.
var finishedServiceCursor = uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")

func applyServiceCursors(ctx context.Context, visits *ent.ServiceVisitQuery, history *ent.HistoricalEventQuery, visit, historical uuid.UUID) error {
	switch visit {
	case uuid.Nil:
	case finishedServiceCursor:
		visits.Where(servicevisit.IDEQ(uuid.Nil))
	default:
		anchor, err := visits.Clone().Where(servicevisit.ID(visit)).WithEntry().Only(ctx)
		if err != nil {
			return err
		}
		day := anchor.Edges.Entry.Date
		visits.Where(servicevisit.Or(servicevisit.HasEntryWith(maintenanceentry.DateLT(day)),
			servicevisit.And(servicevisit.HasEntryWith(maintenanceentry.DateEQ(day)), servicevisit.IDGT(visit))))
	}
	switch historical {
	case uuid.Nil:
	case finishedServiceCursor:
		history.Where(historicalevent.IDEQ(uuid.Nil))
	default:
		anchor, err := history.Clone().Where(historicalevent.ID(historical)).Only(ctx)
		if err != nil {
			return err
		}
		history.Where(historicalevent.Or(historicalevent.DateFromLT(anchor.DateFrom),
			historicalevent.And(historicalevent.DateFromEQ(anchor.DateFrom), historicalevent.IDGT(historical))))
	}
	return nil
}

func visitHistoryLines(ctx context.Context, db *ent.Client, out ServiceHistoryPage, visits []*ent.ServiceVisit, history []*ent.HistoricalEvent) (ServiceHistoryPage, error) {
	visitIDs := make([]uuid.UUID, 0, len(visits))
	historyIDs := make([]uuid.UUID, 0, len(history))
	itemsByRecord := make(map[uuid.UUID]uuid.UUID, len(visits)+len(history))
	items := make([]uuid.UUID, 0, len(visits)+len(history))
	for _, row := range visits {
		itemsByRecord[row.ID] = row.EntityID
		items = append(items, row.EntityID)
		visitIDs = append(visitIDs, row.ID)
	}
	sources, err := db.HistoricalEvent.Query().Where(historicalevent.GroupID(out.GroupID),
		historicalevent.ReconciledVisitIDIn(visitIDs...)).
		Select(historicalevent.FieldID, historicalevent.FieldReconciledVisitID).All(ctx)
	if err != nil {
		return out, err
	}
	sourceByVisit := make(map[uuid.UUID]*uuid.UUID, len(sources))
	for _, source := range sources {
		sourceByVisit[*source.ReconciledVisitID] = &source.ID
	}
	for _, row := range visits {
		summary := serviceVisitSummary(row)
		summary.Notes = ""
		summary.SourceHistoryID = sourceByVisit[row.ID]
		out.Visits = append(out.Visits, summary)
	}
	for _, row := range history {
		itemsByRecord[row.ID] = row.EntityID
		items = append(items, row.EntityID)
		historyIDs = append(historyIDs, row.ID)
		summary := historicalSummary(row)
		summary.Notes = ""
		out.Historical = append(out.Historical, summary)
	}
	profiles, err := db.VehicleProfile.Query().Where(vehicleprofile.HasEntityWith(entity.HasGroupWith(group.ID(out.GroupID))), vehicleprofile.EntityIDIn(items...)).All(ctx)
	if err != nil {
		return out, err
	}
	kinds := make(map[uuid.UUID]string, len(profiles))
	for _, profile := range profiles {
		kinds[profile.EntityID] = profile.Kind
	}
	rows, err := db.ServiceLine.Query().Where(serviceline.Or(serviceline.VisitIDIn(visitIDs...),
		serviceline.HistoricalEventIDIn(historyIDs...))).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return out, err
	}
	byVisit := make(map[uuid.UUID][]ServiceLineView)
	byHistory := make(map[uuid.UUID][]ServiceLineView)
	for _, line := range rows {
		item := ServiceLineView{ID: line.ID, Order: line.LineOrder, LineKind: serviceLineKind(line.OperationKey), RelatedLineID: line.RelatedLineID, ServiceLineInput: ServiceLineInput{OperationKey: line.OperationKey,
			OperationRevision: line.OperationRevision, RoleID: line.RoleID, FollowUp: line.FollowUp}}
		def, err := decodeServiceDefinition(line.Definition)
		if err != nil {
			return out, err
		}
		item.Definition = garage.OperationDefinition{Key: def.Key, Revision: def.Revision, Label: def.Label, Category: def.Category,
			Component: def.Component, Action: def.Action, Effect: def.Effect}
		if line.VisitID != nil {
			item.ServiceOperationLabel = serviceOperationLabel(def.Key, def.Revision, kinds[itemsByRecord[*line.VisitID]])
			byVisit[*line.VisitID] = append(byVisit[*line.VisitID], item)
		} else {
			item.ServiceOperationLabel = serviceOperationLabel(def.Key, def.Revision, kinds[itemsByRecord[*line.HistoricalEventID]])
			byHistory[*line.HistoricalEventID] = append(byHistory[*line.HistoricalEventID], item)
		}
	}
	for i := range out.Visits {
		out.Visits[i].Lines = append(out.Visits[i].Lines, byVisit[out.Visits[i].ID]...)
	}
	for i := range out.Historical {
		out.Historical[i].Lines = append(out.Historical[i].Lines, byHistory[out.Historical[i].ID]...)
	}
	return out, nil
}

type ServiceAnswerSuggestion struct {
	Answers map[string]garage.ServiceAnswer `json:"answers"`
	Date    string                          `json:"date"`
}

func (r *GarageRepository) ServiceAnswerSuggestion(ctx context.Context, gid, itemID uuid.UUID, operation string, revision int, roleID uuid.UUID) (ServiceAnswerSuggestion, error) {
	if _, err := usageItem(ctx, r.db, gid, itemID); err != nil {
		return ServiceAnswerSuggestion{}, err
	}
	p := serviceline.RoleIDIsNil()
	if roleID != uuid.Nil {
		p = serviceline.RoleID(roleID)
	}
	lines, err := r.db.ServiceLine.Query().Where(serviceline.OperationKey(operation), serviceline.OperationRevision(revision), p,
		serviceline.HasVisitWith(servicevisit.GroupID(gid), servicevisit.EntityID(itemID))).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).
		Order(func(s *sql.Selector) {
			visits := sql.Table(servicevisit.Table)
			entries := sql.Table(maintenanceentry.Table)
			s.Join(visits).On(s.C(serviceline.FieldVisitID), visits.C(servicevisit.FieldID)).
				Join(entries).On(visits.C(servicevisit.FieldEntryID), entries.C(maintenanceentry.FieldID)).
				OrderBy(sql.Desc(entries.C(maintenanceentry.FieldDate)), sql.Desc(s.C(serviceline.FieldCreatedAt)), sql.Desc(s.C(serviceline.FieldID)))
		}).Limit(1).All(ctx)
	if err != nil {
		return ServiceAnswerSuggestion{}, err
	}
	if len(lines) == 0 {
		return ServiceAnswerSuggestion{Answers: map[string]garage.ServiceAnswer{}}, nil
	}
	previous := lines[0]
	mapped, err := mapServiceLines(lines)
	if err != nil {
		return ServiceAnswerSuggestion{}, err
	}
	return ServiceAnswerSuggestion{Answers: mapped[0].Answers, Date: types.DateFromDBTime(previous.Edges.Visit.Edges.Entry.Date).String()}, nil
}
