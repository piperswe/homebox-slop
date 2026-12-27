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

func visitReading(ctx context.Context, r *GarageRepository, tx *ent.Tx, gid, itemID uuid.UUID, date string, in *VisitReading, now time.Time) (*uuid.UUID, error) {
	if in == nil {
		return nil, nil
	}
	if in.ReadingID != nil {
		if in.MeterID != nil || in.Observation != nil {
			return nil, garage.ErrServiceInput
		}
		reading, err := tx.UsageReading.Query().Where(usagereading.ID(*in.ReadingID),
			usagereading.HasMeterWith(usagemeter.EntityID(itemID), usagemeter.ModeEQ(usagemeter.ModeCounter))).Only(ctx)
		if err != nil {
			return nil, err
		}
		if reading.ObservedDate != date {
			return nil, fmt.Errorf("%w: the selected reading is on a different calendar day", ErrServiceReading)
		}
		return in.ReadingID, nil
	}
	if in.MeterID == nil || in.Observation == nil || in.Observation.At.Date != date || in.Observation.TripStart != nil || in.Observation.Transition != nil {
		return nil, fmt.Errorf("%w: enter an observation on the visit date or select an existing reading", garage.ErrServiceInput)
	}
	meter, err := usageMetersForItem(tx.Client(), gid, itemID).Where(usagemeter.ID(*in.MeterID), usagemeter.ModeEQ(usagemeter.ModeCounter)).Only(ctx)
	if err != nil {
		return nil, err
	}
	normalized, err := garage.NormalizeQuantity(in.Observation.RawValue, in.Observation.Unit, garage.Dimension(meter.Dimension))
	if err != nil {
		return nil, err
	}
	rows, err := tx.UsageReading.Query().Where(usagereading.MeterID(meter.ID), usagereading.ObservedDate(date)).
		Order(ent.Asc(usagereading.FieldDayOrder)).All(ctx)
	if err != nil {
		return nil, err
	}
	var match *uuid.UUID
	matching := 0
	for _, row := range rows {
		if row.NormalizedValue == normalized {
			if row.DayOrder == in.Observation.At.Order {
				return &row.ID, nil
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
			return nil, ErrServiceReading
		}
		if match != nil {
			return match, nil
		}
		if len(rows) > 0 {
			return nil, ErrServiceReading
		}
	}
	change := UsageReadingChange{ItemID: itemID, MeterID: meter.ID, Source: "manual",
		Update: ReadingUpdate{UsageObservation: *in.Observation}}
	id, err := r.ApplyUsageReading(ctx, tx, gid, change, now)
	return &id, err
}
