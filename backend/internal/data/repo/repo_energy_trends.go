package repo

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const (
	maxEnergyTrendEvents   = 1000
	maxEnergyTrendReadings = 4000
)

// Local dates may have been recorded in different collection time zones.
// Include all possible instants for those dates before finding enclosing resets.
func energyPeriodTimes(period garage.EnergyPeriod) (lower, upper time.Time) {
	if period.From != "" {
		day, _ := time.Parse(time.DateOnly, period.From)
		lower = day.AddDate(0, 0, -1)
	}
	if period.Through != "" {
		day, _ := time.Parse(time.DateOnly, period.Through)
		upper = day.AddDate(0, 0, 2)
		if upper.Year() > 9999 {
			upper = time.Time{}
		}
	}
	return lower, upper
}

func energyHistoryTrends(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod) ([]garage.EnergyTrend, bool, error) {
	var events []*ent.GarageEnergyEvent
	for _, stream := range []garage.EnergyStream{garage.Fuel, garage.Charging} {
		if period.Stream != "" && stream != period.Stream {
			continue
		}
		rows, err := energyTrendEvents(ctx, db, gid, itemID, period, stream, maxEnergyTrendEvents-len(events))
		if err != nil {
			return nil, false, err
		}
		if len(events)+len(rows) > maxEnergyTrendEvents {
			return []garage.EnergyTrend{}, true, nil
		}
		events = append(events, rows...)
	}
	readings, limited, err := energyReadingHistory(ctx, db, gid, itemID, period, events)
	if err != nil || limited {
		return []garage.EnergyTrend{}, limited, err
	}
	observations := make([]garage.EnergyObservation, 0, len(events))
	for _, event := range events {
		observation, err := energyObservation(event, readings, gid, itemID)
		if err != nil {
			return nil, false, err
		}
		observations = append(observations, observation)
	}
	trends, err := garage.EnergyTrends(observations, period)
	for i := range trends {
		trend := &trends[i]
		slices.Reverse(trend.Intervals)
		const maxIntervals = 100
		if count := len(trend.Intervals); count > maxIntervals {
			trend.EarlierIntervals = count - maxIntervals
			trend.Intervals = trend.Intervals[:maxIntervals]
		}
	}
	return trends, false, err
}

func energyTrendEvents(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod, stream garage.EnergyStream, remaining int) ([]*ent.GarageEnergyEvent, error) {
	query := energyForItem(db, gid, itemID).Where(garageenergyevent.StreamEQ(garageenergyevent.Stream(stream)))
	// A full observation or known gap always resets the stream, including the
	// unmatched charge targets. Partial targets cannot establish that context.
	resets := query.Clone().Where(garageenergyevent.Or(garageenergyevent.Removed(true),
		garageenergyevent.GapBefore(true), garageenergyevent.Full(true))).Select(garageenergyevent.FieldOccurredAt)
	lower, upper := energyPeriodTimes(period)
	if period.From != "" {
		anchor, err := resets.Clone().Where(garageenergyevent.OccurredAtLT(lower)).
			Order(ent.Desc(garageenergyevent.FieldOccurredAt)).First(ctx)
		if err == nil {
			query.Where(garageenergyevent.OccurredAtGTE(anchor.OccurredAt))
		} else if !ent.IsNotFound(err) {
			return nil, err
		}
	}
	if !upper.IsZero() {
		anchor, err := resets.Clone().Where(garageenergyevent.OccurredAtGTE(upper)).
			Order(ent.Asc(garageenergyevent.FieldOccurredAt)).First(ctx)
		if err == nil {
			query.Where(garageenergyevent.OccurredAtLTE(anchor.OccurredAt))
		} else if !ent.IsNotFound(err) {
			return nil, err
		}
	}
	return query.Limit(remaining + 1).WithExpense(func(q *ent.GarageExpenseQuery) {
		q.Where(garageexpense.GroupID(gid), garageexpense.EntityID(itemID))
	}).WithReading().All(ctx)
}

func energyReadingHistory(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod, events []*ent.GarageEnergyEvent) (map[uuid.UUID]*garage.EnergyReading, bool, error) {
	meterIDs, readingIDs := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	var lastReadingDate string
	for _, event := range events {
		reading := event.Edges.Reading
		// An out-of-period observation provides boundary context but never a distance endpoint.
		if reading != nil && period.Includes(event.LocalDate) && reading.ObservedDate == event.LocalDate &&
			(reading.ObservedTime == "" || reading.ObservedTime == event.LocalTime) {
			meterIDs[reading.MeterID], readingIDs[reading.ID] = true, true
			lastReadingDate = max(lastReadingDate, reading.ObservedDate)
		}
	}
	readings := make(map[uuid.UUID]*garage.EnergyReading, len(readingIDs))
	if len(readingIDs) == 0 {
		return readings, false, nil
	}
	meters, err := energyReadingMeters(db, gid, itemID).Where(usagemeter.IDIn(slices.Collect(maps.Keys(meterIDs))...)).All(ctx)
	if err != nil {
		return nil, false, err
	}
	limited, err := loadEnergyMeterHistories(ctx, db, meters, lastReadingDate)
	if err != nil || limited {
		return nil, limited, err
	}
	for _, meter := range meters {
		state, err := unpackMeterHistory(meter)
		if err != nil {
			return nil, false, err
		}
		history, err := state.replay()
		if err != nil {
			return nil, false, err
		}
		if err := state.validateStored(history); err != nil {
			return nil, false, err
		}
		for _, sample := range history.Samples {
			if readingIDs[sample.ID] {
				row := state.readings[sample.ID]
				readings[row.ID] = &garage.EnergyReading{MeterID: meter.ID, KnownKM: sample.Known, Continuity: sample.Continuity,
					At: garage.UsagePoint{Date: row.ObservedDate, Time: row.ObservedTime, Order: row.DayOrder}}
			}
		}
	}
	return readings, false, nil
}

func loadEnergyMeterHistories(ctx context.Context, db *ent.Client, meters []*ent.UsageMeter, lastReadingDate string) (bool, error) {
	byID := make(map[uuid.UUID]*ent.UsageMeter, len(meters))
	for _, meter := range meters {
		byID[meter.ID] = meter
	}
	ids := slices.Collect(maps.Keys(byID))
	readings, err := db.UsageReading.Query().Where(usagereading.MeterIDIn(ids...),
		usagereading.ObservedDateLTE(lastReadingDate)).Limit(maxEnergyTrendReadings + 1).All(ctx)
	if err != nil || len(readings) > maxEnergyTrendReadings {
		return len(readings) > maxEnergyTrendReadings, err
	}
	usedSegments := make(map[uuid.UUID]struct{})
	for _, row := range readings {
		meter := byID[row.MeterID]
		meter.Edges.Readings = append(meter.Edges.Readings, row)
		usedSegments[row.SegmentID] = struct{}{}
	}
	segments, err := db.MeterSegment.Query().Where(metersegment.MeterIDIn(ids...), metersegment.Or(
		metersegment.KindEQ(metersegment.KindInitial), metersegment.IDIn(slices.Collect(maps.Keys(usedSegments))...),
	)).All(ctx)
	if err != nil {
		return false, err
	}
	for _, row := range segments {
		meter := byID[row.MeterID]
		meter.Edges.Segments = append(meter.Edges.Segments, row)
	}
	return false, nil
}
