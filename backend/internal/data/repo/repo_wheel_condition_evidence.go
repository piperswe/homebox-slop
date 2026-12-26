package repo

import (
	"context"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
)

// WheelConditionEvidence points to the original observation and carries the
// exact comparison value in the condition rule's requested unit.
type WheelConditionEvidence struct {
	Measurement WheelMeasurementView
	Value       string
	Unit        string
}

type wheelConditionSource struct {
	timeline wheelTimeline
	at       garage.UsagePoint
	rows     []*ent.GarageWheelMeasurement
}

// WheelConditionObservations reads wheel evidence for a physical tire or a
// vehicle corner without creating duplicate schedule-condition rows.
func (r *GarageRepository) WheelConditionObservations(ctx context.Context, gid, item uuid.UUID, position, signal, unit string, at garage.UsagePoint) ([]WheelConditionEvidence, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := assertEntityInGroup(ctx, tx.Entity, gid, item); err != nil {
		return nil, err
	}
	source, err := loadWheelConditionSource(ctx, tx.Client(), gid, []uuid.UUID{item}, at)
	if err != nil {
		return nil, err
	}
	return source.observations(item, position, signal, unit)
}

func loadWheelConditionSource(ctx context.Context, db *ent.Client, gid uuid.UUID, items []uuid.UUID, at garage.UsagePoint) (wheelConditionSource, error) {
	source := wheelConditionSource{at: at}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return source, err
	}
	source.timeline, err = loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return source, err
	}
	var tires []uuid.UUID
	for tire, spec := range source.timeline.specs {
		if spec.Kind == garage.TireKind && slices.ContainsFunc(items, func(item uuid.UUID) bool {
			_, mounted := source.timeline.positionOf(tire, item, at, true)
			return mounted
		}) {
			tires = append(tires, tire)
		}
	}
	ids := append(slices.Clone(items), tires...)
	source.rows, err = db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid),
		garagewheelmeasurement.ObservedDateLTE(at.Date), garagewheelmeasurement.Or(garagewheelmeasurement.ItemIDIn(ids...),
			garagewheelmeasurement.TireIDIn(tires...))).WithRole().WithLine().All(ctx)
	return source, err
}

type wheelObservationPoint struct {
	item, tire, wheelMount, setMount uuid.UUID
	position                         string
}

func (s wheelConditionSource) observationPoint(item uuid.UUID, position string, at garage.UsagePoint) wheelObservationPoint {
	point := wheelObservationPoint{item: item, position: position}
	if position == "" && s.timeline.specs[item].Kind == garage.TireKind {
		point.tire = item
		return point
	}
	for part, spec := range s.timeline.specs {
		mount := s.timeline.mountAt(part, at, true)
		if spec.Kind == garage.WheelSetKind && mount.HostID == item && slices.Contains(spec.Positions, position) {
			point.setMount = mount.ID
			continue
		}
		if spec.Kind != garage.TireKind && spec.Kind != garage.WheelKind {
			continue
		}
		corner, found := s.timeline.positionOf(part, item, at, true)
		if found && corner == position {
			if spec.Kind == garage.TireKind {
				point.tire = part
			} else {
				point.wheelMount = mount.ID
			}
		}
	}
	return point
}

func (s wheelConditionSource) matches(row *ent.GarageWheelMeasurement, point wheelObservationPoint, at garage.UsagePoint) bool {
	if point.tire != uuid.Nil {
		return row.ItemID == point.tire || optionalID(row.TireID) == point.tire
	}
	if row.ItemID != point.item || row.TireID != nil || row.Edges.Role == nil || row.Edges.Role.Position != point.position {
		return false
	}
	return s.observationPoint(point.item, point.position, at) == point
}

func (s wheelConditionSource) observations(item uuid.UUID, position, signal, unit string) ([]WheelConditionEvidence, error) {
	out := []WheelConditionEvidence{}
	kind := wheelConditionKind(signal)
	if kind == "" || (position == "" && s.timeline.specs[item].Kind != garage.TireKind) {
		return out, nil
	}
	factor, _, err := garage.NormalizeWheelQuantity(kind, "1", unit)
	if err != nil {
		return out, nil
	}
	point := s.observationPoint(item, position, s.at)
	unitSize, _ := new(big.Rat).SetString(factor)
	treadAt := make(map[garage.UsagePoint]int)
	for _, row := range s.rows {
		at := readWheelObservation(row).At
		if row.Kind != kind || (kind == garage.WheelPressure && row.Basis != "cold") ||
			garage.CompareUsagePoints(at, s.at) > 0 || (at.Date == s.at.Date && s.at.Time != "" && at.Time > s.at.Time) ||
			!s.matches(row, point, at) {
			continue
		}
		measurement, err := wheelMeasurementView(row)
		if err != nil {
			return nil, err
		}
		value, _ := new(big.Rat).SetString(measurement.CanonicalValue)
		value.Quo(value, unitSize)
		evidence := WheelConditionEvidence{Measurement: measurement, Value: value.RatString(), Unit: unit}
		if kind == garage.WheelTread {
			if earlier, exists := treadAt[at]; exists {
				previous, _ := new(big.Rat).SetString(out[earlier].Value)
				if value.Cmp(previous) < 0 || (value.Cmp(previous) == 0 && slices.Compare(row.ID[:], out[earlier].Measurement.ID[:]) < 0) {
					out[earlier] = evidence
				}
				continue
			}
			treadAt[at] = len(out)
		}
		out = append(out, evidence)
	}
	return out, nil
}

func (s wheelConditionSource) projectCondition(item uuid.UUID, role *ent.EquipmentRole, rule garage.ServiceConditionRule) ([]garage.ServiceConditionObservation, error) {
	if rule.Comparison == garage.ServiceConditionIndicator {
		return nil, nil
	}
	position := ""
	if role != nil {
		if role.Component != garage.TireKind || !knownWheelPosition(role.Position) {
			return nil, nil
		}
		position = role.Position
	}
	evidence, err := s.observations(item, position, rule.Signal, rule.Unit)
	if err != nil {
		return nil, err
	}
	result := make([]garage.ServiceConditionObservation, 0, len(evidence))
	for _, observation := range evidence {
		row := observation.Measurement
		result = append(result, garage.ServiceConditionObservation{
			ID: row.ID, Target: rule.Target, Signal: rule.Signal, Value: row.Value, Unit: row.Unit,
			Method: row.Basis, Verified: true, WheelMeasurementID: &row.ID, WheelVisitID: row.VisitID,
			ComparisonValue: observation.Value, ComparisonUnit: observation.Unit,
			// Wheel order is local to the observation owner. An associated
			// visit is provenance and does not assert post-service ordering.
			At: garage.ServicePoint{Dates: garage.ServiceDateRange{Earliest: row.At.Date, Latest: row.At.Date},
				Order: row.At.Order, OrderMeter: row.ItemID, LocalTime: row.At.Time},
		})
	}
	return result, nil
}

func isWheelConditionReference(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (bool, error) {
	return db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid), garagewheelmeasurement.ID(id)).Exist(ctx)
}

func wheelConditionKind(signal string) string {
	switch signal {
	case "cold_pressure":
		return garage.WheelPressure
	case garage.WheelTread:
		return garage.WheelTread
	default:
		return ""
	}
}

// A typed reference can survive a transfer. Only evidence associated with a
// physical tire can originate on another item in the same collection.
const restoredWheelConditionMismatch = `wheel.id IS NOT NULL AND (
	wheel.group_id <> e.group_entities OR r.mode <> 'condition' OR
	(r.condition_signal <> 'tread_depth' OR wheel.kind <> 'tread_depth') AND
	(r.condition_signal <> 'cold_pressure' OR wheel.kind <> 'pressure' OR wheel.basis <> 'cold') OR
	(wheel.item_id <> e.id AND wheel.tire_id IS NULL AND COALESCE(wheel_source.kind, '') <> 'tire'))`
