package repo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

type EnergyExpenseView struct {
	ID       uuid.UUID `json:"id"`
	Amount   *string   `json:"amount,omitempty" extensions:"x-nullable,x-omitempty"`
	Currency string    `json:"currency"`
}

type EnergyEventView struct {
	garage.EnergyMeasurement
	ID        uuid.UUID         `json:"id"`
	At        time.Time         `json:"at"`
	LocalDate string            `json:"localDate"`
	LocalTime string            `json:"localTime"`
	ReadingID *uuid.UUID        `json:"readingId,omitempty" extensions:"x-nullable,x-omitempty"`
	Expense   EnergyExpenseView `json:"expense"`
	Station   string            `json:"station,omitempty"   extensions:"x-nullable,x-omitempty"`
	Revision  int               `json:"revision"`
}

type EnergyPage struct {
	GroupID      uuid.UUID            `json:"groupId"`
	EntityID     uuid.UUID            `json:"entityId"`
	Currency     string               `json:"currency"`
	TimeZone     string               `json:"timeZone"`
	Distance     string               `json:"distanceUnit"`
	MixedTravel  bool                 `json:"mixedTravel"`
	CanWrite     bool                 `json:"canWrite"`
	Events       []EnergyEventView    `json:"events"`
	Trends       []garage.EnergyTrend `json:"trends"`
	TrendLimited bool                 `json:"trendLimited"`
	NextCursor   *uuid.UUID           `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type EnergyReadingOption struct {
	ID        uuid.UUID `json:"id"`
	Meter     string    `json:"meter"`
	Quantity  string    `json:"quantity"`
	Unit      string    `json:"unit"`
	LocalTime string    `json:"localTime,omitempty"`
	Order     int       `json:"order"`
}

type EnergySources struct {
	GroupID  uuid.UUID             `json:"groupId"`
	EntityID uuid.UUID             `json:"entityId"`
	Day      string                `json:"day"`
	Readings []EnergyReadingOption `json:"readings"`
	Expenses []EnergyExpenseView   `json:"expenses"`
	Limited  bool                  `json:"limited"`
}

func energyExpenseView(expense *ent.GarageExpense) EnergyExpenseView {
	out := EnergyExpenseView{ID: expense.ID, Currency: strings.ToUpper(expense.Currency)}
	if expense.AmountMinor == nil {
		return out
	}
	digits := strconv.FormatInt(*expense.AmountMinor, 10)
	exponent := expense.CurrencyExponent
	if exponent > 0 {
		if len(digits) <= exponent {
			digits = strings.Repeat("0", exponent-len(digits)+1) + digits
		}
		decimal := len(digits) - exponent
		digits = digits[:decimal] + "." + digits[decimal:]
	}
	out.Amount = &digits
	return out
}

func energyMeasurementView(row *ent.GarageEnergyEvent) garage.EnergyMeasurement {
	return garage.EnergyMeasurement{Stream: garage.EnergyStream(row.Stream), EnergyType: row.EnergyType,
		Quantity: row.Quantity, Unit: row.Unit, Basis: garage.EnergyBasis(row.Basis), Full: row.Full,
		EndCharge: row.EndCharge, GapBefore: row.GapBefore}
}

func energyEventView(row *ent.GarageEnergyEvent, includeStation bool) EnergyEventView {
	out := EnergyEventView{EnergyMeasurement: energyMeasurementView(row), ID: row.ID, At: row.OccurredAt.UTC(),
		LocalDate: row.LocalDate, LocalTime: row.LocalTime, ReadingID: row.ReadingID,
		Expense: energyExpenseView(row.Edges.Expense), Revision: row.Revision}
	if includeStation {
		out.Station = row.Station
	}
	return out
}

func (r *GarageRepository) EnergyEvent(ctx context.Context, gid, itemID, id uuid.UUID, includeStation bool) (EnergyEventView, error) {
	row, err := energyForItem(r.db, gid, itemID).Where(garageenergyevent.ID(id), garageenergyevent.Removed(false)).
		WithExpense(func(q *ent.GarageExpenseQuery) { q.Where(garageexpense.GroupID(gid), garageexpense.EntityID(itemID)) }).Only(ctx)
	if err != nil {
		return EnergyEventView{}, err
	}
	if row.Edges.Expense == nil {
		return EnergyEventView{}, fmt.Errorf("%w: energy expense is missing", garage.ErrEnergyInput)
	}
	return energyEventView(row, includeStation), nil
}

func (r *GarageRepository) EnergyHistory(ctx context.Context, gid, itemID uuid.UUID, period garage.EnergyPeriod, cursor uuid.UUID, size int, includeStations, paused bool) (EnergyPage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return EnergyPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := energyVehicle(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return EnergyPage{}, err
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return EnergyPage{}, err
	}
	rows, err := energyHistoryPage(ctx, tx.Client(), gid, itemID, period, cursor, size)
	if err != nil {
		return EnergyPage{}, err
	}
	profile := item.Edges.VehicleProfile
	out := EnergyPage{GroupID: gid, EntityID: itemID, Currency: collection.Currency, TimeZone: collection.GarageTimeZone,
		CanWrite: collection.GarageEnabled && !paused, Distance: profile.DistanceUnit,
		MixedTravel: profile.Propulsion == "hybrid", Events: []EnergyEventView{}}
	if len(rows) > size {
		rows = rows[:size]
		out.NextCursor = &rows[size-1].ID
	}
	for _, row := range rows {
		if row.Edges.Expense == nil {
			return EnergyPage{}, fmt.Errorf("%w: energy expense is missing", garage.ErrEnergyInput)
		}
		out.Events = append(out.Events, energyEventView(row, includeStations))
	}
	out.Trends, out.TrendLimited, err = energyHistoryTrends(ctx, tx.Client(), gid, itemID, period)
	return out, err
}

func energyHistoryPage(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod, cursor uuid.UUID, size int) ([]*ent.GarageEnergyEvent, error) {
	query := energyForItem(db, gid, itemID).Where(garageenergyevent.Removed(false))
	if period.Stream != "" {
		query.Where(garageenergyevent.StreamEQ(garageenergyevent.Stream(period.Stream)))
	}
	lower, upper := energyPeriodTimes(period)
	if period.From != "" {
		query.Where(garageenergyevent.LocalDateGTE(period.From), garageenergyevent.OccurredAtGTE(lower))
	}
	if period.Through != "" {
		query.Where(garageenergyevent.LocalDateLTE(period.Through))
		if !upper.IsZero() {
			query.Where(garageenergyevent.OccurredAtLT(upper))
		}
	}
	if cursor != uuid.Nil {
		last, err := query.Clone().Where(garageenergyevent.IDEQ(cursor)).Select(garageenergyevent.FieldOccurredAt).Only(ctx)
		if err != nil {
			return nil, err
		}
		query.Where(garageenergyevent.OccurredAtLTE(last.OccurredAt),
			garageenergyevent.Or(garageenergyevent.OccurredAtLT(last.OccurredAt), garageenergyevent.IDLT(cursor)))
	}
	return query.Limit(size + 1).WithExpense(func(q *ent.GarageExpenseQuery) {
		q.Where(garageexpense.GroupID(gid), garageexpense.EntityID(itemID))
	}).Order(ent.Desc(garageenergyevent.FieldOccurredAt, garageenergyevent.FieldID)).All(ctx)
}

func energyObservation(row *ent.GarageEnergyEvent, readings map[uuid.UUID]*garage.EnergyReading, gid, itemID uuid.UUID) (garage.EnergyObservation, error) {
	out := garage.EnergyObservation{EnergyMeasurement: energyMeasurementView(row), ID: row.ID,
		At: row.OccurredAt, Day: row.LocalDate, Removed: row.Removed}
	if row.Removed {
		return out, nil
	}
	expense := row.Edges.Expense
	if expense == nil {
		return out, fmt.Errorf("%w: energy expense is missing", garage.ErrEnergyInput)
	}
	if err := ValidateGarageEnergyExpense(expense, gid, itemID, energyCategory(out.Stream), row.LocalDate); err != nil {
		return out, err
	}
	out.Price = garage.EnergyPrice{Currency: strings.ToUpper(expense.Currency), Minor: expense.AmountMinor, Exponent: expense.CurrencyExponent}
	if row.ReadingID != nil {
		reading := readings[*row.ReadingID]
		// Corrections may move a reading out of the original stop or session.
		if reading != nil && reading.At.Date == row.LocalDate && (reading.At.Time == "" || reading.At.Time == row.LocalTime) {
			out.Reading = reading
		}
	}
	return out, nil
}

func (r *GarageRepository) EnergySources(ctx context.Context, gid, itemID uuid.UUID, stream garage.EnergyStream, at time.Time) (EnergySources, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return EnergySources{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := energyVehicle(ctx, tx.Client(), gid, itemID); err != nil {
		return EnergySources{}, err
	}
	day, clock, err := energyDay(ctx, tx.Client(), gid, at)
	if err != nil {
		return EnergySources{}, err
	}
	out := EnergySources{GroupID: gid, EntityID: itemID, Day: day, Readings: []EnergyReadingOption{}, Expenses: []EnergyExpenseView{}}
	const maxChoices = 100
	readings, err := energyReadingMeters(tx.Client(), gid, itemID).QueryReadings().Where(usagereading.ObservedDateEQ(day),
		usagereading.ObservedTimeIn("", clock)).WithMeter(func(q *ent.UsageMeterQuery) { q.Select(usagemeter.FieldName) }).
		Order(ent.Asc(usagereading.FieldDayOrder, usagereading.FieldID)).Limit(maxChoices + 1).All(ctx)
	if err != nil {
		return out, err
	}
	out.Limited = len(readings) > maxChoices
	for _, row := range readings[:min(len(readings), maxChoices)] {
		out.Readings = append(out.Readings, EnergyReadingOption{ID: row.ID, Meter: row.Edges.Meter.Name,
			Quantity: row.RawValue, Unit: row.RawUnit, LocalTime: row.ObservedTime, Order: row.DayOrder})
	}
	expenses, err := tx.GarageExpense.Query().Where(garageexpense.GroupIDEQ(gid), garageexpense.EntityIDEQ(itemID),
		garageexpense.CategoryEQ(string(energyCategory(stream))), garageexpense.KindEQ(garage.ExpenseCharge),
		garageexpense.DateEQ(day), unlinkedEnergyExpense).Order(ent.Asc(garageexpense.FieldID)).Limit(maxChoices + 1).All(ctx)
	if err != nil {
		return out, err
	}
	out.Limited = out.Limited || len(expenses) > maxChoices
	for _, expense := range expenses[:min(len(expenses), maxChoices)] {
		out.Expenses = append(out.Expenses, energyExpenseView(expense))
	}
	return out, nil
}

func unlinkedEnergyExpense(s *entsql.Selector) {
	events := entsql.Table(garageenergyevent.Table)
	s.Where(entsql.NotExists(entsql.Select(events.C(garageenergyevent.FieldExpenseID)).From(events).
		Where(entsql.ColumnsEQ(events.C(garageenergyevent.FieldExpenseID), s.C(garageexpense.FieldID)))))
}
