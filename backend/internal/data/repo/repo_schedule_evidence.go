package repo

import (
	"context"
	"maps"
	"slices"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const verifiedHistoricalService = "verified"

func loadScheduleMeters(ctx context.Context, db *ent.Client, gid uuid.UUID, itemIDs []uuid.UUID, meterIDs map[uuid.UUID]bool, today string) (map[uuid.UUID]garage.ServiceMeterHistory, error) {
	meters := make(map[uuid.UUID]garage.ServiceMeterHistory, len(meterIDs))
	if len(meterIDs) == 0 {
		return meters, nil
	}
	query := db.UsageMeter.Query().Where(usagemeter.IDIn(slices.Collect(maps.Keys(meterIDs))...), usagemeter.EntityIDIn(itemIDs...),
		usagemeter.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	const maxMeterEvidence = 20000
	readings, err := query.Clone().QueryReadings().Count(ctx)
	if err != nil {
		return nil, err
	}
	remaining := maxMeterEvidence - readings
	if remaining < 0 {
		return nil, ErrScheduleProjectionLimit
	}
	segments, err := query.Clone().QuerySegments().Count(ctx)
	if err != nil {
		return nil, err
	}
	if segments > remaining {
		return nil, ErrScheduleProjectionLimit
	}
	rows, err := query.WithSegments().WithReadings().All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		meter, err := unpackMeterHistory(row)
		if err != nil {
			return nil, err
		}
		history, err := meter.replay()
		if err != nil {
			return nil, err
		}
		if err := meter.validateStored(history); err != nil {
			return nil, err
		}
		for len(history.Samples) > 0 && history.Samples[len(history.Samples)-1].Date > today {
			history.Samples = history.Samples[:len(history.Samples)-1]
		}
		override := ""
		if row.AnnualOverride != nil {
			override = *row.AnnualOverride
		}
		rate, err := history.ExactAnnualRate(override)
		if err != nil {
			return nil, err
		}
		observations := make(map[uuid.UUID]garage.UsageObservation, len(meter.records))
		for _, record := range meter.records {
			observations[record.ID] = record.UsageObservation
		}
		meters[row.ID] = garage.ServiceMeterHistory{Usage: history, Observations: observations, AnnualRate: rate}
	}
	return meters, nil
}

func scheduleServiceLineScope(db *ent.Client, gid uuid.UUID, itemIDs ...uuid.UUID) *ent.ServiceLineQuery {
	return db.ServiceLine.Query().Where(serviceline.Or(
		serviceline.HasVisitWith(servicevisit.GroupID(gid), servicevisit.EntityIDIn(itemIDs...)),
		serviceline.HasHistoricalEventWith(historicalevent.GroupID(gid), historicalevent.EntityIDIn(itemIDs...), historicalevent.ReconciledVisitIDIsNil()),
	))
}

func scheduleServiceLines(db *ent.Client, gid uuid.UUID, itemIDs ...uuid.UUID) *ent.ServiceLineQuery {
	withProfile := func(query *ent.EntityQuery) { query.WithVehicleProfile() }
	return scheduleServiceLineScope(db, gid, itemIDs...).
		WithVisit(func(query *ent.ServiceVisitQuery) { query.WithEntry().WithReading().WithEntity(withProfile) }).
		WithHistoricalEvent(func(query *ent.HistoricalEventQuery) { query.WithEntity(withProfile) })
}

func scheduleTargetLinePredicates(targets map[garage.ServiceTarget]bool) []predicate.ServiceLine {
	matches := make([]predicate.ServiceLine, 0, len(targets))
	for target := range targets {
		role := serviceline.RoleIDIsNil()
		if target.RoleID != uuid.Nil {
			role = serviceline.RoleID(target.RoleID)
		}
		matches = append(matches, serviceline.And(role, serviceline.OperationKey(target.Operation), serviceline.Effect(target.Effect)))
	}
	return matches
}

func boundedScheduleServiceLines(ctx context.Context, query *ent.ServiceLineQuery) ([]*ent.ServiceLine, error) {
	const maxScheduleLines = 4096
	lines, err := query.Limit(maxScheduleLines + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(lines) > maxScheduleLines {
		return nil, ErrScheduleProjectionLimit
	}
	return lines, nil
}

type historicalMeterKey struct {
	item      uuid.UUID
	dimension garage.Dimension
}

// Readings on historical service do not identify a meter. Associate one only
// when there is exactly one counter for that dimension on the item, including
// counters that are not referenced by any schedule.
func loadHistoricalScheduleMeters(ctx context.Context, db *ent.Client, lines []*ent.ServiceLine, meters map[uuid.UUID]garage.ServiceMeterHistory) (map[historicalMeterKey]uuid.UUID, error) {
	if len(meters) == 0 || !slices.ContainsFunc(lines, func(line *ent.ServiceLine) bool {
		history := line.Edges.HistoricalEvent
		return history != nil && history.Confidence == verifiedHistoricalService && history.ReportedReading != ""
	}) {
		return nil, nil
	}
	rows, err := db.UsageMeter.Query().Where(
		usagemeter.IDIn(slices.Collect(maps.Keys(meters))...), usagemeter.ModeEQ(usagemeter.ModeCounter),
		func(sel *entsql.Selector) {
			other := entsql.Table(usagemeter.Table).As("other_counter")
			sel.Where(entsql.NotExists(entsql.Select(other.C(usagemeter.FieldID)).From(other).Where(entsql.And(
				entsql.ColumnsEQ(other.C(usagemeter.FieldEntityID), sel.C(usagemeter.FieldEntityID)),
				entsql.ColumnsEQ(other.C(usagemeter.FieldDimension), sel.C(usagemeter.FieldDimension)),
				entsql.ColumnsNEQ(other.C(usagemeter.FieldID), sel.C(usagemeter.FieldID)),
				entsql.EQ(other.C(usagemeter.FieldMode), usagemeter.ModeCounter),
			))))
		},
	).Select(usagemeter.FieldEntityID, usagemeter.FieldDimension).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[historicalMeterKey]uuid.UUID, len(rows))
	for _, row := range rows {
		out[historicalMeterKey{row.EntityID, garage.Dimension(row.Dimension)}] = row.ID
	}
	return out, nil
}

func scheduleServiceEvidence(line *ent.ServiceLine) (uuid.UUID, garage.ServiceCompletion) {
	completion := garage.ServiceCompletion{
		ID: line.ID, Target: garage.ServiceTarget{RoleID: optionalScheduleID(line.RoleID), Operation: line.OperationKey, Effect: line.Effect},
	}
	if visit := line.Edges.Visit; visit != nil && visit.Edges.Entry != nil {
		day := types.DateFromDBTime(visit.Edges.Entry.Date).String()
		completion.At = garage.ServicePoint{Dates: garage.ServiceDateRange{Earliest: day, Latest: day}, Visit: visit.ID}
		completion.Verified = garage.HasInventoryDate(visit.Edges.Entry.Date)
		if !completion.Verified {
			completion.At.Dates = garage.ServiceDateRange{}
		}
		if reading := visit.Edges.Reading; completion.Verified && reading != nil && reading.ObservedDate == day {
			completion.At.Order, completion.At.OrderMeter, completion.At.LocalTime = reading.DayOrder, reading.MeterID, reading.ObservedTime
			completion.Usage = map[uuid.UUID]garage.ServiceUsageAnchor{reading.MeterID: {ReadingID: reading.ID}}
		}
		return visit.EntityID, completion
	}
	if history := line.Edges.HistoricalEvent; history != nil {
		completion.At = garage.ServicePoint{Dates: garage.ServiceDateRange{Earliest: history.DateFrom, Latest: history.DateTo}, Visit: history.ID}
		completion.Verified = history.Confidence == verifiedHistoricalService
		return history.EntityID, completion
	}
	return uuid.Nil, completion
}

func scheduleEvidenceWithHistoricalUsage(line *ent.ServiceLine, meters map[historicalMeterKey]uuid.UUID, histories map[uuid.UUID]garage.ServiceMeterHistory) (uuid.UUID, garage.ServiceCompletion) {
	owner, completion := scheduleServiceEvidence(line)
	history := line.Edges.HistoricalEvent
	if history == nil || !completion.Verified || len(meters) == 0 ||
		!garage.ValidServiceDay(history.DateFrom) || !garage.ValidServiceDay(history.DateTo) {
		return owner, completion
	}
	for _, unit := range garage.MeterUnits() {
		if unit.Key != history.ReadingUnit {
			continue
		}
		meter := meters[historicalMeterKey{owner, unit.Dimension}]
		if meter != uuid.Nil {
			if value, err := garage.NormalizeQuantity(history.ReportedReading, unit.Key, unit.Dimension); err == nil {
				lifetime := histories[meter].Usage.HistoricalCounterLifetime(completion.At.Dates, value)
				if lifetime != "" {
					completion.Usage = map[uuid.UUID]garage.ServiceUsageAnchor{meter: {Lifetime: lifetime}}
				}
			}
		}
		break
	}
	return owner, completion
}

func scheduleBaselineSource(line *ent.ServiceLine) *garage.ServiceBaselineSource {
	if line == nil {
		return nil
	}
	source := &garage.ServiceBaselineSource{Label: line.OperationKey}
	var item *ent.Entity
	switch {
	case line.Edges.Visit != nil && line.Edges.Visit.Edges.Entry != nil:
		visit := line.Edges.Visit
		source.RecordID, source.Kind, source.Title = visit.ID, "visit", visit.Edges.Entry.Name
		item = visit.Edges.Entity
	case line.Edges.HistoricalEvent != nil:
		history := line.Edges.HistoricalEvent
		source.RecordID, source.Kind, source.Title = history.ID, "historical", history.Title
		item = history.Edges.Entity
	default:
		return nil
	}
	if def, err := decodeServiceDefinition(line.Definition); err == nil {
		source.Label = def.Label
	}
	if item != nil && item.Edges.VehicleProfile != nil {
		label := serviceOperationLabel(line.OperationKey, line.OperationRevision, item.Edges.VehicleProfile.Kind)
		source.DisplayLabel, source.LabelVariant = label.DisplayLabel, label.LabelVariant
	}
	return source
}
