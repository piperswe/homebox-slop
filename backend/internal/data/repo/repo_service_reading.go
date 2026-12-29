package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

func visitReading(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, date string, in *VisitReading, now time.Time) (*uuid.UUID, error) {
	if in == nil {
		return nil, nil
	}
	plan, err := planVisitReading(ctx, tx.Client(), gid, itemID, date, in, now)
	if err != nil {
		return nil, err
	}
	id, err := plan.record(ctx, tx, now)
	return &id, err
}

type visitReadingPlan struct {
	existing   uuid.UUID
	newReading *plannedUsageReading
}

func (p visitReadingPlan) record(ctx context.Context, tx *ent.Tx, now time.Time) (uuid.UUID, error) {
	if p.newReading == nil {
		return p.existing, nil
	}
	return p.newReading.insert(ctx, tx, "", now)
}

func planVisitReading(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, date string, in *VisitReading, now time.Time) (visitReadingPlan, error) {
	if in.ReadingID != nil {
		if in.MeterID != nil || in.Observation != nil {
			return visitReadingPlan{}, garage.ErrServiceInput
		}
		reading, err := db.UsageReading.Query().Where(usagereading.ID(*in.ReadingID),
			usagereading.HasMeterWith(usagemeter.EntityID(itemID), usagemeter.ModeEQ(usagemeter.ModeCounter))).Only(ctx)
		if err != nil {
			return visitReadingPlan{}, err
		}
		if reading.ObservedDate != date {
			return visitReadingPlan{}, fmt.Errorf("%w: the selected reading is on a different calendar day", ErrServiceReading)
		}
		return visitReadingPlan{existing: *in.ReadingID}, nil
	}
	if in.MeterID == nil || in.Observation == nil || in.Observation.At.Date != date || in.Observation.TripStart != nil || in.Observation.Transition != nil {
		return visitReadingPlan{}, fmt.Errorf("%w: enter an observation on the visit date or select an existing reading", garage.ErrServiceInput)
	}
	meter, err := usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(*in.MeterID), usagemeter.ModeEQ(usagemeter.ModeCounter)).Only(ctx)
	if err != nil {
		return visitReadingPlan{}, err
	}
	normalized, err := garage.NormalizeQuantity(in.Observation.RawValue, in.Observation.Unit, garage.Dimension(meter.Dimension))
	if err != nil {
		return visitReadingPlan{}, err
	}
	rows, err := db.UsageReading.Query().Where(usagereading.MeterID(meter.ID), usagereading.ObservedDate(date)).
		Order(ent.Asc(usagereading.FieldDayOrder)).All(ctx)
	if err != nil {
		return visitReadingPlan{}, err
	}
	var match *uuid.UUID
	matching := 0
	for _, row := range rows {
		if row.NormalizedValue == normalized {
			if row.DayOrder == in.Observation.At.Order {
				return visitReadingPlan{existing: row.ID}, nil
			}
			matching++
			match = &row.ID
		}
	}
	// An exact ordered match is reusable. A confirmed separate observation
	// must keep the caller's order rather than silently sharing another
	// reading with the same value.
	if !in.ConfirmSameDay {
		if matching > 1 {
			return visitReadingPlan{}, ErrServiceReading
		}
		if match != nil {
			return visitReadingPlan{existing: *match}, nil
		}
		if len(rows) > 0 {
			return visitReadingPlan{}, ErrServiceReading
		}
	}
	change := UsageReadingChange{ItemID: itemID, MeterID: meter.ID, Source: "manual",
		Update: ReadingUpdate{UsageObservation: *in.Observation}}
	planned, err := planUsageReading(ctx, db, gid, change, now)
	if err != nil {
		return visitReadingPlan{}, err
	}
	return visitReadingPlan{newReading: &planned}, nil
}
