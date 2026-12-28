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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const (
	maxEnergyTrendEvents   = 1000
	maxEnergyTrendContext  = 64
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
	trends := make([]garage.EnergyTrend, 0, 2)
	limited := false
	for _, stream := range []garage.EnergyStream{garage.Fuel, garage.Charging} {
		if period.Stream != "" && stream != period.Stream {
			continue
		}
		streamPeriod := period
		streamPeriod.Stream = stream
		events, projection, err := energyTrendEvents(ctx, db, gid, itemID, streamPeriod)
		if err != nil {
			return nil, false, err
		}
		if events == nil && projection.CostsOnly {
			limited = true
			continue
		}
		var readings map[uuid.UUID]*garage.EnergyReading
		if !projection.CostsOnly {
			readings, projection.CostsOnly, err = energyReadingHistory(ctx, db, gid, itemID, streamPeriod, events)
			if err != nil {
				return nil, false, err
			}
		}
		limited = limited || projection.CostsOnly
		observations := make([]garage.EnergyObservation, 0, len(events))
		for _, event := range events {
			observation, err := energyObservation(event, readings, gid, itemID)
			if err != nil {
				return nil, false, err
			}
			observations = append(observations, observation)
		}
		result, err := garage.EnergyTrendsWithContext(observations, streamPeriod, projection)
		if err != nil {
			return nil, false, err
		}
		trend := result[0]
		slices.Reverse(trend.Intervals)
		const maxIntervals = 100
		if count := len(trend.Intervals); count > maxIntervals {
			trend.EarlierIntervals = count - maxIntervals
			trend.Intervals = trend.Intervals[:maxIntervals]
		}
		trends = append(trends, trend)
	}
	return trends, limited, nil
}

func energyTrendEvents(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod) ([]*ent.GarageEnergyEvent, garage.EnergyTrendContext, error) {
	scoped := energyForItem(db, gid, itemID).Where(garageenergyevent.StreamEQ(garageenergyevent.Stream(period.Stream))).
		WithExpense(func(q *ent.GarageExpenseQuery) {
			q.Where(garageexpense.GroupID(gid), garageexpense.EntityID(itemID))
		})
	lower, upper := energyPeriodTimes(period)
	core := scoped.Clone()
	if !lower.IsZero() {
		core.Where(garageenergyevent.OccurredAtGTE(lower))
	}
	if !upper.IsZero() {
		core.Where(garageenergyevent.OccurredAtLT(upper))
	}
	var projection garage.EnergyTrendContext
	events, err := core.Clone().WithReading().Limit(maxEnergyTrendEvents + 1).All(ctx)
	if err != nil {
		return nil, projection, err
	}
	if len(events) > maxEnergyTrendEvents {
		// Date padding can include events from a different local day. Preserve
		// exact period totals when only the wider chronological span is too big.
		projection.CostsOnly = true
		if period.From == "" && period.Through == "" {
			return nil, projection, nil
		}
		if period.From != "" {
			core.Where(garageenergyevent.LocalDateGTE(period.From))
		}
		if period.Through != "" {
			core.Where(garageenergyevent.LocalDateLTE(period.Through))
		}
		events, err = core.Limit(maxEnergyTrendEvents + 1).All(ctx)
		if len(events) > maxEnergyTrendEvents {
			events = nil
		}
		return events, projection, err
	}
	if !lower.IsZero() {
		// A short period can use the remaining event budget to reach a known
		// reset for exact grouping. Busy periods still get some context.
		budget := max(maxEnergyTrendContext, maxEnergyTrendEvents-len(events))
		before, clipped, err := energyTrendEdge(ctx, scoped.Clone().Where(garageenergyevent.OccurredAtLT(lower)), budget, true)
		if err != nil {
			return nil, projection, err
		}
		events = append(events, before...)
		projection.BeforeClipped = clipped
	}
	if !upper.IsZero() {
		after, clipped, err := energyTrendEdge(ctx, scoped.Clone().Where(garageenergyevent.OccurredAtGTE(upper)), maxEnergyTrendContext, false)
		if err != nil {
			return nil, projection, err
		}
		events = append(events, after...)
		projection.AfterClipped = clipped
	}
	return events, projection, nil
}

func energyTrendEdge(ctx context.Context, query *ent.GarageEnergyEventQuery, budget int, before bool) ([]*ent.GarageEnergyEvent, bool, error) {
	order := ent.Asc(garageenergyevent.FieldOccurredAt, garageenergyevent.FieldID)
	if before {
		order = ent.Desc(garageenergyevent.FieldOccurredAt, garageenergyevent.FieldID)
	}
	// A full observation or known gap always resets the stream, including
	// unmatched charge targets. Context beyond that reset is unnecessary.
	anchor, err := query.Clone().Where(garageenergyevent.Or(garageenergyevent.Removed(true),
		garageenergyevent.GapBefore(true), garageenergyevent.Full(true))).Select(garageenergyevent.FieldOccurredAt).
		Order(order).First(ctx)
	switch {
	case ent.IsNotFound(err):
	case err != nil:
		return nil, false, err
	case before:
		query.Where(garageenergyevent.OccurredAtGTE(anchor.OccurredAt))
	default:
		query.Where(garageenergyevent.OccurredAtLTE(anchor.OccurredAt))
	}
	rows, err := query.Order(order).Limit(budget + 1).All(ctx)
	return rows[:min(len(rows), budget)], len(rows) > budget, err
}

func energyReadingHistory(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, period garage.EnergyPeriod, events []*ent.GarageEnergyEvent) (map[uuid.UUID]*garage.EnergyReading, bool, error) {
	bounds := map[uuid.UUID]*ent.UsageReading{}
	readingIDs := map[uuid.UUID]bool{}
	for _, event := range events {
		reading := event.Edges.Reading
		// An out-of-period observation provides boundary context but never a distance endpoint.
		if reading != nil && period.Includes(event.LocalDate) && reading.ObservedDate == event.LocalDate &&
			(reading.ObservedTime == "" || reading.ObservedTime == event.LocalTime) {
			readingIDs[reading.ID] = true
			previous := bounds[reading.MeterID]
			if previous == nil || previous.ObservedDate < reading.ObservedDate ||
				(previous.ObservedDate == reading.ObservedDate && previous.DayOrder < reading.DayOrder) {
				bounds[reading.MeterID] = reading
			}
		}
	}
	readings := make(map[uuid.UUID]*garage.EnergyReading, len(readingIDs))
	if len(readingIDs) == 0 {
		return readings, false, nil
	}
	meters, err := energyReadingMeters(db, gid, itemID).Where(usagemeter.IDIn(slices.Collect(maps.Keys(bounds))...)).All(ctx)
	if err != nil {
		return nil, false, err
	}
	limited, err := loadEnergyMeterHistories(ctx, db, meters, bounds)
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

func loadEnergyMeterHistories(ctx context.Context, db *ent.Client, meters []*ent.UsageMeter, bounds map[uuid.UUID]*ent.UsageReading) (bool, error) {
	if len(meters) == 0 {
		return false, nil
	}
	byID := make(map[uuid.UUID]*ent.UsageMeter, len(meters))
	filters := make([]predicate.UsageReading, 0, len(meters))
	for _, meter := range meters {
		byID[meter.ID] = meter
		bound := bounds[meter.ID]
		filters = append(filters, usagereading.And(usagereading.MeterID(meter.ID), usagereading.Or(
			usagereading.ObservedDateLT(bound.ObservedDate),
			usagereading.And(usagereading.ObservedDate(bound.ObservedDate), usagereading.DayOrderLTE(bound.DayOrder)),
		)))
	}
	ids := slices.Collect(maps.Keys(byID))
	readings, err := db.UsageReading.Query().Where(usagereading.Or(filters...)).Limit(maxEnergyTrendReadings + 1).All(ctx)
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
