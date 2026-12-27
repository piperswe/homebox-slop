package repo

import (
	"context"
	"maps"
	"slices"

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
		completion.Verified = history.Confidence == "verified"
		return history.EntityID, completion
	}
	return uuid.Nil, completion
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
