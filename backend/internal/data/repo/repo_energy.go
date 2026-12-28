package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

var (
	ErrEnergyExpenseInUse = errors.New("this expense belongs to an energy record")
	ErrEnergyTimestamp    = errors.New("an energy record in this stream already has this timestamp")
)

type EnergyPriceInput struct {
	Amount   *string `json:"amount,omitempty"   extensions:"x-nullable,x-omitempty"`
	Currency string  `json:"currency,omitempty" extensions:"x-nullable,x-omitempty"`
}

type EnergyUpdate struct {
	garage.EnergyMeasurement
	At               time.Time         `json:"at"`
	ReadingID        *uuid.UUID        `json:"readingId,omitempty" extensions:"x-nullable,x-omitempty"`
	ExpenseID        *uuid.UUID        `json:"expenseId,omitempty" extensions:"x-nullable,x-omitempty"`
	Price            *EnergyPriceInput `json:"price,omitempty"     extensions:"x-nullable,x-omitempty"`
	Station          *string           `json:"station,omitempty"   extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int               `json:"expectedRevision"`
	RequestKey       string            `json:"requestKey"`
}

type EnergyRemoval struct {
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

func (in EnergyUpdate) Validate(existing bool) error {
	if _, err := in.Normalize(); err != nil {
		return err
	}
	if in.At.Year() < 1800 || in.At.Year() > 9999 || in.At.Nanosecond() != 0 ||
		(in.ReadingID != nil && *in.ReadingID == uuid.Nil) || (in.ExpenseID != nil && *in.ExpenseID == uuid.Nil) {
		return fmt.Errorf("%w: provide a timestamp to seconds and valid references", garage.ErrEnergyInput)
	}
	if in.Price != nil && (existing || in.ExpenseID != nil) {
		return fmt.Errorf("%w: edit existing prices on the linked expense", garage.ErrEnergyInput)
	}
	if in.Station != nil && !garage.ServiceText(*in.Station, 160, false) {
		return fmt.Errorf("%w: invalid station name", garage.ErrEnergyInput)
	}
	if (!existing && in.ExpectedRevision != 0) || (existing && in.ExpectedRevision < 1) {
		return ErrServiceRevision
	}
	return nil
}

func energyForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageEnergyEventQuery {
	return db.GarageEnergyEvent.Query().Where(garageenergyevent.EntityID(itemID),
		garageenergyevent.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func energyVehicle(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (*ent.Entity, error) {
	return db.Entity.Query().Where(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)), entity.HasVehicleProfile(),
		entity.QuantityEQ(1), entity.HasEntityTypeWith(entitytype.IsLocation(false))).WithVehicleProfile().Only(ctx)
}

func energyCategory(stream garage.EnergyStream) garage.CostCategory {
	if stream == garage.Fuel {
		return garage.CostFuel
	}
	return garage.CostCharging
}

func energyDay(ctx context.Context, db *ent.Client, gid uuid.UUID, at time.Time) (string, string, error) {
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return "", "", err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return "", "", err
	}
	local := at.In(zone)
	return local.Format(time.DateOnly), local.Format("15:04"), nil
}

func energyReadingMeters(db *ent.Client, gid, itemID uuid.UUID) *ent.UsageMeterQuery {
	return usageMetersForItem(db, gid, itemID).Where(usagemeter.DimensionEQ(usagemeter.DimensionDistance),
		usagemeter.ModeEQ(usagemeter.ModeCounter))
}

func validateEnergyReading(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, id *uuid.UUID, date, clock string) error {
	if id == nil {
		return nil
	}
	reading, err := energyReadingMeters(db, gid, itemID).QueryReadings().Where(usagereading.ID(*id)).Only(ctx)
	if err != nil {
		return err
	}
	if reading.ObservedDate != date || (reading.ObservedTime != "" && reading.ObservedTime != clock) {
		return fmt.Errorf("%w: choose a distance reading observed at this stop or session", garage.ErrEnergyInput)
	}
	return nil
}

func (r *GarageRepository) ApplyEnergy(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in EnergyUpdate, now time.Time, createExpense func(GarageExpenseInput) (uuid.UUID, error)) (uuid.UUID, error) {
	item, err := energyVehicle(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	day, clock, err := energyDay(ctx, tx.Client(), gid, in.At)
	if err != nil {
		return uuid.Nil, err
	}
	var old *ent.GarageEnergyEvent
	if id != uuid.Nil {
		old, err = energyForItem(tx.Client(), gid, itemID).Where(garageenergyevent.ID(id), garageenergyevent.Removed(false)).Only(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		if err := checkServiceRevision(old.Revision, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		if garage.EnergyStream(old.Stream) != in.Stream {
			return uuid.Nil, fmt.Errorf("%w: the energy stream cannot change on an existing record", garage.ErrEnergyInput)
		}
		if old.OccurredAt.Equal(in.At) {
			day, clock = old.LocalDate, old.LocalTime
		}
	}
	if dispositionFields(item) != nil {
		today, err := usageLocalDay(ctx, tx.Client(), gid, now)
		if err != nil {
			return uuid.Nil, err
		}
		if day == today && (old == nil || old.LocalDate != today) {
			return uuid.Nil, fmt.Errorf("%w: only historical energy records can be added for a former vehicle", garage.ErrEnergyInput)
		}
	}
	if err := checkUsageSale(item, day, "manual"); err != nil {
		return uuid.Nil, err
	}
	if in.At.After(now) || !garage.ValidServiceDay(day) {
		return uuid.Nil, fmt.Errorf("%w: record a stop or session in the past", garage.ErrEnergyInput)
	}
	if old == nil || !old.OccurredAt.Equal(in.At) || !equalEnergyID(old.ReadingID, in.ReadingID) {
		if err := validateEnergyReading(ctx, tx.Client(), gid, itemID, in.ReadingID, day, clock); err != nil {
			return uuid.Nil, err
		}
	}
	duplicates := energyForItem(tx.Client(), gid, itemID).Where(garageenergyevent.IDNEQ(id), garageenergyevent.Removed(false),
		garageenergyevent.StreamEQ(garageenergyevent.Stream(in.Stream)), garageenergyevent.OccurredAtEQ(in.At))
	if exists, err := duplicates.Exist(ctx); exists || err != nil {
		if err != nil {
			return uuid.Nil, err
		}
		return uuid.Nil, ErrEnergyTimestamp
	}
	expenseID, err := linkEnergyExpense(ctx, tx, gid, itemID, id, old, in, day, createExpense)
	if err != nil {
		return uuid.Nil, err
	}
	if old == nil {
		create := tx.GarageEnergyEvent.Create().SetEntityID(itemID).SetStream(garageenergyevent.Stream(in.Stream)).
			SetCreatedAt(now).SetRevision(1)
		applyEnergyMeasurement(create.Mutation(), in, expenseID, day, clock, now)
		saved, err := create.Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return saved.ID, nil
	}
	update := tx.GarageEnergyEvent.UpdateOneID(id).Where(garageenergyevent.Revision(old.Revision)).AddRevision(1)
	applyEnergyMeasurement(update.Mutation(), in, expenseID, day, clock, now)
	return id, update.Exec(ctx)
}

func equalEnergyID(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func linkEnergyExpense(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, old *ent.GarageEnergyEvent, in EnergyUpdate, day string, createExpense func(GarageExpenseInput) (uuid.UUID, error)) (uuid.UUID, error) {
	category := energyCategory(in.Stream)
	var expenseID uuid.UUID
	switch {
	case in.ExpenseID != nil:
		expenseID = *in.ExpenseID
	case old != nil && old.ExpenseID != nil:
		expenseID = *old.ExpenseID
	default:
		title := "Fuel stop"
		if in.Stream == garage.Charging {
			title = "Charge session"
		}
		return createExpense(GarageExpenseInput{Date: day, Category: category, Kind: garage.ExpenseCharge, Title: title})
	}
	row, err := ResolveGarageExpense(ctx, tx.Client(), gid, itemID, expenseID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := ValidateGarageEnergyExpense(row, gid, itemID, category, day); err != nil {
		return uuid.Nil, err
	}
	linked, err := tx.GarageEnergyEvent.Query().Where(garageenergyevent.ExpenseIDEQ(expenseID),
		garageenergyevent.IDNEQ(id)).Exist(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if linked {
		return uuid.Nil, ErrEnergyExpenseInUse
	}
	return expenseID, nil
}

func applyEnergyMeasurement(m *ent.GarageEnergyEventMutation, in EnergyUpdate, expenseID uuid.UUID, day, clock string, now time.Time) {
	m.SetOccurredAt(in.At.UTC())
	m.SetLocalDate(day)
	m.SetLocalTime(clock)
	m.SetExpenseID(expenseID)
	m.SetEnergyType(in.EnergyType)
	m.SetQuantity(in.Quantity)
	m.SetUnit(in.Unit)
	m.SetBasis(string(in.Basis))
	m.SetFull(in.Full)
	m.SetGapBefore(in.GapBefore)
	m.SetUpdatedAt(now)
	if in.ReadingID != nil {
		m.SetReadingID(*in.ReadingID)
	} else {
		m.ClearReadingID()
	}
	if in.EndCharge != nil {
		m.SetEndCharge(*in.EndCharge)
	} else {
		m.ClearEndCharge()
	}
	if in.Station != nil {
		m.SetStation(strings.TrimSpace(*in.Station))
	}
}

func (r *GarageRepository) RemoveEnergy(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in EnergyRemoval, now time.Time) (uuid.UUID, error) {
	row, err := energyForItem(tx.Client(), gid, itemID).Where(garageenergyevent.ID(id), garageenergyevent.Removed(false)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	// Keep the position in the stream as a gap, and release both references.
	err = tx.GarageEnergyEvent.UpdateOneID(id).Where(garageenergyevent.Revision(row.Revision)).
		SetRemoved(true).ClearReadingID().ClearExpenseID().SetStation("").SetEnergyType("").SetQuantity("").
		SetUnit("").SetBasis("").SetFull(false).ClearEndCharge().SetGapBefore(false).SetUpdatedAt(now).AddRevision(1).Exec(ctx)
	return id, err
}
