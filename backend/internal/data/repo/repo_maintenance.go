package repo

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type MaintenanceEntryWithDetails struct {
	MaintenanceEntry
	ItemName          string                  `json:"itemName"`
	ItemID            uuid.UUID               `json:"itemID"`
	EffectiveStatus   MaintenanceFilterStatus `json:"effectiveStatus"`
	Today             string                  `json:"today"`
	TimeZone          string                  `json:"timeZone"`
	ServiceVisitID    *uuid.UUID              `json:"serviceVisitId,omitempty"   extensions:"x-nullable,x-omitempty"`
	AppointmentID     *uuid.UUID              `json:"appointmentId,omitempty"    extensions:"x-nullable,x-omitempty"`
	ProviderID        *uuid.UUID              `json:"providerId,omitempty"       extensions:"x-nullable,x-omitempty"`
	ProviderName      string                  `json:"providerName,omitempty"     extensions:"x-nullable,x-omitempty"`
	ServiceCost       *garage.ServiceCost     `json:"serviceCost,omitempty"      extensions:"x-nullable,x-omitempty"`
	CurrencyExponent  int                     `json:"currencyExponent,omitempty" extensions:"x-nullable,x-omitempty"`
	SpendAmount       *float64                `json:"spendAmount,omitempty"      extensions:"x-nullable,x-omitempty"`
	CountsAsSpend     bool                    `json:"countsAsSpend"`
	LegacyCostOmitted bool                    `json:"legacyCostOmitted"`
}

type MaintenanceFilterStatus string

const (
	MaintenanceFilterStatusScheduled MaintenanceFilterStatus = "scheduled"
	MaintenanceFilterStatusCompleted MaintenanceFilterStatus = "completed"
	MaintenanceFilterStatusBoth      MaintenanceFilterStatus = "both"
)

type MaintenanceFilters struct {
	// LocalDate lets browser clients filter date-only entries on their own day
	// when the collection calendar is disabled.
	LocalDate  string                  `json:"localDate,omitempty"  schema:"localDate"  extensions:"x-nullable,x-omitempty"`
	Status     MaintenanceFilterStatus `json:"status"               schema:"status"`
	Operation  string                  `json:"operation,omitempty"  schema:"operation"  extensions:"x-nullable,x-omitempty"`
	DateFrom   string                  `json:"dateFrom,omitempty"   schema:"dateFrom"   extensions:"x-nullable,x-omitempty"`
	DateTo     string                  `json:"dateTo,omitempty"     schema:"dateTo"     extensions:"x-nullable,x-omitempty"`
	ProviderID string                  `json:"providerId,omitempty" schema:"providerId" extensions:"x-nullable,x-omitempty"`
	MileageMin string                  `json:"mileageMin,omitempty" schema:"mileageMin" extensions:"x-nullable,x-omitempty"`
	MileageMax string                  `json:"mileageMax,omitempty" schema:"mileageMax" extensions:"x-nullable,x-omitempty"`
}

func completedMaintenance(today time.Time) predicate.MaintenanceEntry {
	return maintenanceentry.And(maintenanceentry.DateGTE(firstInventoryDate),
		maintenanceentry.DateLT(today.AddDate(0, 0, 1)))
}

func scheduledMaintenance(today time.Time) predicate.MaintenanceEntry {
	return maintenanceentry.Or(maintenanceentry.DateIsNil(), maintenanceentry.Not(completedMaintenance(today)))
}

func (r *MaintenanceEntryRepository) GetAllMaintenance(ctx context.Context, groupID uuid.UUID, filters MaintenanceFilters) ([]MaintenanceEntryWithDetails, error) {
	return r.GetAllMaintenanceAt(ctx, groupID, filters, time.Now())
}

// GetAllMaintenanceAt evaluates status and relative dates against the supplied clock.
func (r *MaintenanceEntryRepository) GetAllMaintenanceAt(ctx context.Context, groupID uuid.UUID, filters MaintenanceFilters, now time.Time) ([]MaintenanceEntryWithDetails, error) {
	return r.listMaintenance(ctx, groupID, nil, filters, now)
}

func maintenanceCalendar(collection *ent.Group, now time.Time) (today, zone string, err error) {
	settings := GarageSettings{Enabled: collection.GarageEnabled, TimeZone: collection.GarageTimeZone}
	if !settings.UsesCollectionCalendar() {
		return now.UTC().Format(time.DateOnly), "", nil
	}
	today, err = serviceDay(settings.TimeZone, now)
	return today, settings.TimeZone, err
}

func (r *MaintenanceEntryRepository) listMaintenance(ctx context.Context, gid uuid.UUID, itemID *uuid.UUID, filters MaintenanceFilters, now time.Time) ([]MaintenanceEntryWithDetails, error) {
	// One snapshot, so an entry is not returned without the booking it had when it was read.
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	g, err := db.Group.Get(ctx, gid)
	if ent.IsNotFound(err) {
		return []MaintenanceEntryWithDetails{}, nil
	}
	if err != nil {
		return nil, err
	}
	today, zone, err := maintenanceCalendar(g, now)
	if err != nil {
		return nil, err
	}
	if zone == "" && filters.LocalDate != "" {
		if !garage.ValidServiceDay(filters.LocalDate) {
			return nil, fmt.Errorf("%w: invalid local calendar day", garage.ErrServiceInput)
		}
		today = filters.LocalDate
	}
	query := db.MaintenanceEntry.Query().Where(
		maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
		withoutAppointment(serviceappointment.StateCancelled),
	)
	if itemID != nil {
		query.Where(maintenanceentry.EntityID(*itemID))
	}
	completed := completedMaintenance(types.DateFromString(today).Time())
	switch filters.Status {
	case MaintenanceFilterStatusScheduled:
		query.Where(scheduledMaintenance(types.DateFromString(today).Time())).Order(maintenanceentry.ByScheduledDate())
	case MaintenanceFilterStatusCompleted:
		query.Where(completed).Order(maintenanceentry.ByDate(sql.OrderDesc()))
	case "", MaintenanceFilterStatusBoth:
		query.Order(maintenanceentry.ByScheduledDate(sql.OrderDesc()), maintenanceentry.ByDate(sql.OrderDesc()))
	default:
		return nil, fmt.Errorf("%w: unknown status %s", garage.ErrServiceInput, filters.Status)
	}
	matcher, err := maintenanceFilter(filters)
	if err != nil {
		return nil, err
	}
	rows, err := query.WithEntity().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MaintenanceEntryWithDetails, 0, len(rows))
	// Bound SQL parameter counts even for older installations with long logs.
	for start := 0; start < len(rows); start += 300 {
		batch, err := maintenanceDetails(ctx, db, gid, zone, today, rows[start:min(start+300, len(rows))], matcher)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
	}
	return out, nil
}

type maintenanceMatcher struct {
	filters          MaintenanceFilters
	provider         uuid.UUID
	minimum, maximum *big.Rat
}

func maintenanceFilter(f MaintenanceFilters) (maintenanceMatcher, error) {
	m := maintenanceMatcher{filters: f}
	if (f.DateFrom != "" && !garage.ValidServiceDay(f.DateFrom)) ||
		(f.DateTo != "" && !garage.ValidServiceDay(f.DateTo)) ||
		(f.DateTo != "" && f.DateFrom > f.DateTo) {
		return m, fmt.Errorf("%w: enter a valid date range", garage.ErrServiceInput)
	}
	var err error
	if f.ProviderID != "" {
		m.provider, err = uuid.Parse(f.ProviderID)
		if err != nil || m.provider == uuid.Nil {
			return m, fmt.Errorf("%w: invalid provider ID", garage.ErrServiceInput)
		}
	}
	for raw, target := range map[*string]**big.Rat{&f.MileageMin: &m.minimum, &f.MileageMax: &m.maximum} {
		if *raw == "" {
			continue
		}
		canonical, err := garage.NormalizeQuantity(*raw, "mi", garage.Distance)
		if err != nil {
			return m, err
		}
		*target, _ = new(big.Rat).SetString(canonical)
	}
	if m.minimum != nil && m.maximum != nil && m.minimum.Cmp(m.maximum) > 0 {
		return m, fmt.Errorf("%w: invalid mileage range", garage.ErrServiceInput)
	}
	return m, nil
}

func (m maintenanceMatcher) matches(row MaintenanceEntryWithDetails, visit *ent.ServiceVisit, hasOperation bool) bool {
	f := m.filters
	day := row.CompletedDate.String()
	if row.EffectiveStatus == MaintenanceFilterStatusScheduled && !row.ScheduledDate.Time().IsZero() {
		day = row.ScheduledDate.String()
	}
	if (f.DateFrom != "" && day < f.DateFrom) || (f.DateTo != "" && (day == "" || day > f.DateTo)) ||
		(f.ProviderID != "" && (row.ProviderID == nil || *row.ProviderID != m.provider)) || (f.Operation != "" && !hasOperation) {
		return false
	}
	if m.minimum == nil && m.maximum == nil {
		return true
	}
	if visit == nil || visit.Edges.Reading == nil || visit.Edges.Reading.Edges.Meter == nil ||
		string(visit.Edges.Reading.Edges.Meter.Dimension) != string(garage.Distance) {
		return false
	}
	value, ok := new(big.Rat).SetString(visit.Edges.Reading.NormalizedValue)
	return ok && (m.minimum == nil || value.Cmp(m.minimum) >= 0) && (m.maximum == nil || value.Cmp(m.maximum) <= 0)
}

func maintenanceDetails(ctx context.Context, db *ent.Client, gid uuid.UUID, zone, today string, rows []*ent.MaintenanceEntry, matcher maintenanceMatcher) ([]MaintenanceEntryWithDetails, error) {
	entries := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, row.ID)
	}
	bookings, err := db.ServiceAppointment.Query().Where(serviceappointment.EntryIDIn(entries...),
		serviceappointment.StateEQ(serviceappointment.StatePending),
		serviceappointment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).All(ctx)
	if err != nil {
		return nil, err
	}
	booked := make(map[uuid.UUID]*uuid.UUID, len(bookings))
	for _, appointment := range bookings {
		booked[appointment.EntryID] = &appointment.ID
	}
	query := db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntryIDIn(entries...))
	if matcher.minimum != nil || matcher.maximum != nil {
		query.WithReading(func(q *ent.UsageReadingQuery) { q.WithMeter() })
	}
	visits, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	byEntry := make(map[uuid.UUID]*ent.ServiceVisit, len(visits))
	ids := make([]uuid.UUID, 0, len(visits))
	for _, v := range visits {
		byEntry[v.EntryID] = v
		ids = append(ids, v.ID)
	}
	withOperation := make(map[uuid.UUID]bool)
	if matcher.filters.Operation != "" {
		lines, err := db.ServiceLine.Query().Where(serviceline.VisitIDIn(ids...),
			serviceline.OperationKey(matcher.filters.Operation)).Select(serviceline.FieldVisitID).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			withOperation[*line.VisitID] = true
		}
	}
	out := make([]MaintenanceEntryWithDetails, 0, len(rows))
	for _, row := range rows {
		mapped := MaintenanceEntryWithDetails{MaintenanceEntry: mapMaintenanceEntry(row), ItemName: row.Edges.Entity.Name,
			ItemID: row.EntityID, Today: today, TimeZone: zone, EffectiveStatus: MaintenanceFilterStatusScheduled}
		if day := mapped.CompletedDate.String(); garage.HasInventoryDate(mapped.CompletedDate.Time()) && day <= today {
			mapped.EffectiveStatus = MaintenanceFilterStatusCompleted
		}
		mapped.SpendAmount = maintenanceInventorySpend(row, mapped.EffectiveStatus == MaintenanceFilterStatusCompleted)
		if zone == "" {
			mapped.Today = ""
		}
		if id := booked[row.ID]; id != nil {
			mapped.AppointmentID = id
			mapped.SpendAmount = nil
		}
		v := byEntry[row.ID]
		var visitID uuid.UUID
		if v != nil {
			visitID = v.ID
			cost := visitStoredCost(v)
			mapped.ServiceVisitID, mapped.ServiceCost = &v.ID, &cost
			mapped.ProviderID, mapped.ProviderName, mapped.CurrencyExponent = v.ProviderID, v.ProviderName, v.CurrencyExponent
			mapped.LegacyCostOmitted = cost.CountsAsSpend() && v.TransactionCurrency != nil && cost.Converted == nil
			mapped.SpendAmount = nil
			if cost.CountsAsSpend() && !mapped.LegacyCostOmitted {
				mapped.SpendAmount = &mapped.Cost
			}
		}
		mapped.CountsAsSpend = mapped.SpendAmount != nil
		if matcher.matches(mapped, v, withOperation[visitID]) {
			out = append(out, mapped)
		}
	}
	return out, nil
}
