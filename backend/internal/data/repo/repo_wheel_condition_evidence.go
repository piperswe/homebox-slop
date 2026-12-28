package repo

import (
	"context"
	"maps"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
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
	targets  map[wheelConditionTarget]bool
}

type wheelConditionTarget struct {
	position string
	kind     string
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
	if !usesWheelConditions(scheduleConditionMode, signal, unit) {
		return []WheelConditionEvidence{}, nil
	}
	timeline, err := loadWheelConditionTimeline(ctx, tx.Client(), gid)
	if err != nil {
		return nil, err
	}
	target := wheelConditionTarget{position: position, kind: wheelConditionKind(signal)}
	source, err := timeline.conditionSource(ctx, tx.Client(), gid, item, at, maxItemScheduleReports, map[wheelConditionTarget]bool{target: true})
	if err != nil {
		return nil, err
	}
	return source.observations(item, position, signal, unit)
}

func loadWheelConditionTimeline(ctx context.Context, db *ent.Client, gid uuid.UUID) (wheelTimeline, error) {
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return wheelTimeline{}, err
	}
	return loadWheelTimeline(ctx, db, gid, states)
}

func (t wheelTimeline) conditionSource(ctx context.Context, db *ent.Client, gid, item uuid.UUID, at garage.UsagePoint, limit int, targets map[wheelConditionTarget]bool) (wheelConditionSource, error) {
	source := wheelConditionSource{timeline: t, at: at, targets: targets}
	var matches []predicate.GarageWheelMeasurement
	for target := range targets {
		if match := source.conditionTargetPredicate(item, target); match != nil {
			matches = append(matches, match)
		}
	}
	if len(matches) == 0 {
		return source, nil
	}
	query := db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid), garagewheelmeasurement.Or(matches...),
		garagewheelmeasurement.Or(garagewheelmeasurement.ObservedDateLT(at.Date),
			garagewheelmeasurement.And(garagewheelmeasurement.ObservedDate(at.Date), garagewheelmeasurement.ObservedOrderLTE(at.Order))))
	if at.Time != "" {
		query.Where(garagewheelmeasurement.Or(garagewheelmeasurement.ObservedDateLT(at.Date), garagewheelmeasurement.ObservedTimeLTE(at.Time)))
	}
	rows, err := query.Order(ent.Asc(garagewheelmeasurement.FieldID)).Limit(limit + 1).WithRole().WithLine().All(ctx)
	if err != nil {
		return source, err
	}
	if len(rows) > limit {
		return source, ErrScheduleProjectionLimit
	}
	source.rows = rows
	return source, nil
}

func (s wheelConditionSource) conditionTargetPredicate(item uuid.UUID, target wheelConditionTarget) predicate.GarageWheelMeasurement {
	if target.kind == "" || (target.position == "" && s.timeline.specs[item].Kind != garage.TireKind) {
		return nil
	}
	// A corner may use its own unlinked reports or the history of a tire
	// currently fitted there, including observations recorded at other hosts.
	var targets []predicate.GarageWheelMeasurement
	if tire := s.mountedTire(item, target.position); tire != uuid.Nil {
		targets = append(targets, garagewheelmeasurement.ItemID(tire), garagewheelmeasurement.TireID(tire))
	}
	if target.position != "" {
		cutoff := s.lastCornerChange(item, target.position)
		targets = append(targets, garagewheelmeasurement.And(garagewheelmeasurement.ItemID(item), garagewheelmeasurement.TireIDIsNil(),
			garagewheelmeasurement.HasRoleWith(equipmentrole.Position(target.position)),
			garagewheelmeasurement.Or(garagewheelmeasurement.ObservedDateGT(cutoff.Date),
				garagewheelmeasurement.And(garagewheelmeasurement.ObservedDate(cutoff.Date), garagewheelmeasurement.ObservedOrderGTE(cutoff.Order)))))
	}
	kind := garagewheelmeasurement.Kind(target.kind)
	if target.kind == garage.WheelPressure {
		kind = garagewheelmeasurement.And(kind, garagewheelmeasurement.Basis("cold"))
	}
	return garagewheelmeasurement.And(kind, garagewheelmeasurement.Or(targets...))
}

func (d *scheduleData) loadScheduleWheelEvidence(ctx context.Context, db *ent.Client, gid, item uuid.UUID, today string, targets map[wheelConditionTarget]bool) error {
	current := d.wheels[item]
	maps.Copy(targets, current.targets)
	if len(targets) == len(current.targets) {
		return nil
	}
	if d.wheelTimeline == nil {
		timeline, err := loadWheelConditionTimeline(ctx, db, gid)
		if err != nil {
			return err
		}
		d.wheelTimeline = &timeline
	}
	at := garage.UsagePoint{Date: today, Order: 1_000_000}
	source, err := d.wheelTimeline.conditionSource(ctx, db, gid, item, at, maxItemScheduleReports-len(d.conditions[item]), targets)
	if err != nil {
		return err
	}
	d.wheels[item] = source
	return nil
}

func (s wheelConditionSource) mountedTire(item uuid.UUID, position string) uuid.UUID {
	if position == "" && s.timeline.specs[item].Kind == garage.TireKind {
		return item
	}
	for part, spec := range s.timeline.specs {
		if spec.Kind == garage.TireKind {
			if corner, found := s.timeline.positionOf(part, item, s.at, true); found && corner == position {
				return part
			}
		}
	}
	return uuid.Nil
}

func (s wheelConditionSource) lastCornerChange(item uuid.UUID, position string) garage.UsagePoint {
	var latest garage.UsagePoint
	consider := func(mount installationState, at garage.UsagePoint, opening bool) {
		if garage.CompareUsagePoints(at, latest) <= 0 || garage.CompareUsagePoints(at, s.at) > 0 {
			return
		}
		spec := s.timeline.specs[mount.PartID]
		if spec.Kind == garage.WheelSetKind {
			if mount.HostID == item && slices.Contains(spec.Positions, position) {
				latest = at
			}
			return
		}
		role := s.timeline.role(mount)
		if role == nil {
			return
		}
		isNestedTire := spec.Kind != garage.InnerTubeKind && role.Position == garage.WheelNestedSlot
		if isWheelCornerRole(role) || isNestedTire {
			if corner, found := s.timeline.positionOf(mount.PartID, item, at, opening); found && corner == position {
				latest = at
			}
		}
	}
	for _, mounts := range s.timeline.byPart {
		for _, mount := range mounts {
			consider(mount, mount.Start, true)
			if mount.End != nil {
				consider(mount, *mount.End, false)
			}
		}
	}
	return latest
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
	tire := s.mountedTire(item, position)
	var lastChange garage.UsagePoint
	if position != "" {
		lastChange = s.lastCornerChange(item, position)
	}
	unitSize, _ := new(big.Rat).SetString(factor)
	treadAt := make(map[garage.UsagePoint]int)
	for _, row := range s.rows {
		at := readWheelObservation(row).At
		if row.Kind != kind || (kind == garage.WheelPressure && row.Basis != "cold") ||
			garage.CompareUsagePoints(at, s.at) > 0 || (at.Date == s.at.Date && s.at.Time != "" && at.Time > s.at.Time) {
			continue
		}
		onTire := tire != uuid.Nil && (row.ItemID == tire || optionalID(row.TireID) == tire)
		onCorner := position != "" && row.ItemID == item && row.TireID == nil && row.Edges.Role != nil &&
			row.Edges.Role.Position == position && garage.CompareUsagePoints(at, lastChange) >= 0
		if !onTire && !onCorner {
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
		if !wheelConditionRole(role) {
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

func usesWheelConditions(mode, signal, unit string) bool {
	kind := wheelConditionKind(signal)
	if mode != scheduleConditionMode || kind == "" || unit == "" {
		return false
	}
	_, _, err := garage.NormalizeWheelQuantity(kind, "1", unit)
	return err == nil
}

func addWheelConditionTarget(targets map[wheelConditionTarget]bool, role *ent.EquipmentRole, mode, signal, unit string) {
	if !usesWheelConditions(mode, signal, unit) {
		return
	}
	target := wheelConditionTarget{kind: wheelConditionKind(signal)}
	if role != nil {
		target.position = role.Position
	}
	targets[target] = true
}

func wheelConditionRole(role *ent.EquipmentRole) bool {
	return role != nil && role.Component == garage.TireKind && knownWheelPosition(role.Position)
}

// Decisions and bookings preserve which observation backed an occurrence at
// the time. Corrections can later change its basis, position or tire link.
// Current eligibility is checked by projection. Restore validates the stable
// collection boundary, source kind and rule revision.
const restoredWheelConditionMismatch = `wheel.id IS NOT NULL AND (
	wheel.group_id <> e.group_entities OR r.mode <> 'condition' OR
	NOT ((r.condition_signal = 'tread_depth' AND wheel.kind = 'tread_depth') OR
	     (r.condition_signal = 'cold_pressure' AND wheel.kind = 'pressure')))`
