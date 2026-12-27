package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type WheelMeasurementInput struct {
	ServiceCommand
	garage.WheelObservation
	Position     string     `json:"position"`
	PositionOnly bool       `json:"positionOnly"`
	TireID       *uuid.UUID `json:"tireId,omitempty" extensions:"x-nullable,x-omitempty"`
	LineID       *uuid.UUID `json:"lineId,omitempty" extensions:"x-nullable,x-omitempty"`
	Reason       string     `json:"reason"`
}

type WheelMeasurementView struct {
	garage.WheelObservation
	ID             uuid.UUID  `json:"id"`
	ItemID         uuid.UUID  `json:"itemId"`
	TireID         *uuid.UUID `json:"tireId,omitempty"  extensions:"x-nullable,x-omitempty"`
	RoleID         *uuid.UUID `json:"roleId,omitempty"  extensions:"x-nullable,x-omitempty"`
	LineID         *uuid.UUID `json:"lineId,omitempty"  extensions:"x-nullable,x-omitempty"`
	VisitID        *uuid.UUID `json:"visitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Position       string     `json:"position"`
	CanonicalValue string     `json:"canonicalValue"`
	CanonicalUnit  string     `json:"canonicalUnit"`
	Revision       int        `json:"revision"`
}

type WheelMeasurementPage struct {
	Measurements []WheelMeasurementView `json:"measurements"`
	NextCursor   *uuid.UUID             `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

// These identities describe the source at correction time. They are part of
// the immutable audit text and may outlive the rows they describe.
type wheelMeasurementCorrection struct {
	garage.WheelObservation
	MeasurementID uuid.UUID  `json:"measurementId"`
	RoleID        *uuid.UUID `json:"roleId,omitempty"`
	Position      string     `json:"position"`
	TireID        *uuid.UUID `json:"tireId,omitempty"`
	LineID        *uuid.UUID `json:"lineId,omitempty"`
}

func wheelMeasurements(db *ent.Client, gid, item uuid.UUID) *ent.GarageWheelMeasurementQuery {
	return db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid),
		garagewheelmeasurement.Or(garagewheelmeasurement.ItemID(item), garagewheelmeasurement.TireID(item)))
}

func wheelMeasurementView(row *ent.GarageWheelMeasurement) (WheelMeasurementView, error) {
	out := WheelMeasurementView{WheelObservation: readWheelObservation(row), ID: row.ID, ItemID: row.ItemID,
		TireID: row.TireID, RoleID: row.RoleID, LineID: row.LineID, Revision: row.Revision}
	if row.Edges.Role != nil {
		out.Position = row.Edges.Role.Position
	}
	if row.Edges.Line != nil {
		out.VisitID = row.Edges.Line.VisitID
	}
	var err error
	out.CanonicalValue, out.CanonicalUnit, err = garage.NormalizeWheelQuantity(row.Kind, row.RawValue, row.RawUnit)
	return out, err
}

func readWheelObservation(row *ent.GarageWheelMeasurement) garage.WheelObservation {
	return garage.WheelObservation{At: garage.UsagePoint{Date: row.ObservedDate, Time: row.ObservedTime, Order: row.ObservedOrder},
		Kind: row.Kind, Value: row.RawValue, Unit: row.RawUnit, Basis: row.Basis, Location: row.Location}
}

func (r *GarageRepository) WheelMeasurements(ctx context.Context, gid, item, cursor uuid.UUID, limit int) (WheelMeasurementPage, error) {
	out := WheelMeasurementPage{Measurements: []WheelMeasurementView{}}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, item); err != nil {
		return out, err
	}
	query := wheelMeasurements(r.db, gid, item).WithRole().WithLine().
		Order(ent.Desc(garagewheelmeasurement.FieldObservedDate, garagewheelmeasurement.FieldObservedOrder, garagewheelmeasurement.FieldID)).Limit(limit + 1)
	if cursor != uuid.Nil {
		row, err := wheelMeasurements(r.db, gid, item).Where(garagewheelmeasurement.ID(cursor)).Only(ctx)
		if err != nil {
			return out, err
		}
		query.Where(garagewheelmeasurement.Or(garagewheelmeasurement.ObservedDateLT(row.ObservedDate),
			garagewheelmeasurement.And(garagewheelmeasurement.ObservedDate(row.ObservedDate),
				garagewheelmeasurement.Or(garagewheelmeasurement.ObservedOrderLT(row.ObservedOrder),
					garagewheelmeasurement.And(garagewheelmeasurement.ObservedOrder(row.ObservedOrder), garagewheelmeasurement.IDLT(row.ID))))))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		out.NextCursor = &rows[limit-1].ID
		rows = rows[:limit]
	}
	for _, row := range rows {
		view, err := wheelMeasurementView(row)
		if err != nil {
			return out, err
		}
		out.Measurements = append(out.Measurements, view)
	}
	return out, nil
}

func (r *GarageRepository) WheelMeasurement(ctx context.Context, gid, item, id uuid.UUID) (WheelMeasurementView, error) {
	row, err := wheelMeasurements(r.db, gid, item).Where(garagewheelmeasurement.ID(id)).WithRole().WithLine().Only(ctx)
	if err != nil {
		return WheelMeasurementView{}, err
	}
	return wheelMeasurementView(row)
}

func (r *GarageRepository) SaveWheelMeasurement(ctx context.Context, tx *ent.Tx, gid, item, id uuid.UUID, actor string, in WheelMeasurementInput, now time.Time) (uuid.UUID, error) {
	db := tx.Client()
	host, err := serviceItem(ctx, db, gid, item)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := in.Validate(today); err != nil {
		return uuid.Nil, err
	}
	if err := checkVisitDate(host, in.At.Date, today); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil && in.At.Date == today && itemLifecycle(host) != garage.Active {
		return uuid.Nil, fmt.Errorf("%w: live observations are paused on this item", garage.ErrInstallationConflict)
	}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return uuid.Nil, err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return uuid.Nil, err
	}
	roleID, tireID, err := wheelMeasurementTarget(ctx, tx, item, in, timeline)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkWheelMeasurementLine(ctx, db, gid, item, in.LineID, in.Position, in.WheelObservation); err != nil {
		return uuid.Nil, err
	}
	return r.writeWheelMeasurement(ctx, tx, gid, item, id, roleID, tireID, actor, in, now)
}

func wheelMeasurementTarget(ctx context.Context, tx *ent.Tx, item uuid.UUID, in WheelMeasurementInput, timeline wheelTimeline) (role, tire *uuid.UUID, err error) {
	spec := timeline.specs[item]
	if in.Position == "" && in.TireID == nil && (spec.Kind == garage.TireKind || spec.Kind == garage.WheelKind) {
		return nil, nil, nil
	}
	positions := spec.Positions
	if spec.Kind != garage.WheelSetKind {
		profile, err := tx.VehicleProfile.Query().Where(vehicleprofile.EntityID(item)).Only(ctx)
		if err != nil {
			return nil, nil, err
		}
		positions = garage.FindWheelLayout(profile.WheelLayout).Positions
	}
	if !slices.Contains(positions, in.Position) {
		return nil, nil, fmt.Errorf("%w: select a wheel position in the configured layout", garage.ErrInstallationInput)
	}
	if in.PositionOnly {
		if in.TireID != nil {
			return nil, nil, fmt.Errorf("%w: a position-only measurement has no physical tire target", garage.ErrInstallationInput)
		}
		role, err = ensureWheelRole(ctx, tx, item, garage.TireKind, in.Position)
		return role, nil, err
	}
	for part, partSpec := range timeline.specs {
		if partSpec.Kind != garage.TireKind {
			continue
		}
		if position, found := timeline.positionOf(part, item, in.At, true); found && position == in.Position {
			tire = &part
			break
		}
	}
	if in.TireID != nil && optionalID(tire) != *in.TireID {
		return nil, nil, fmt.Errorf("%w: the specified tire does not occupy this position at the observation", garage.ErrInstallationConflict)
	}
	role, err = ensureWheelRole(ctx, tx, item, garage.TireKind, in.Position)
	return role, tire, err
}

func checkWheelMeasurementLine(ctx context.Context, db *ent.Client, gid, item uuid.UUID, lineID *uuid.UUID, position string, observation garage.WheelObservation) error {
	if lineID == nil {
		return nil
	}
	lines, err := loadInstallationEvidenceLines(ctx, db, []uuid.UUID{*lineID})
	if err != nil {
		return err
	}
	line := lines[*lineID]
	if line == nil {
		return &ent.NotFoundError{}
	}
	var matches bool
	if v := line.Edges.Visit; v != nil && v.GroupID == gid && v.EntityID == item {
		matches = types.DateFromDBTime(v.Edges.Entry.Date).String() == observation.At.Date
	} else if h := line.Edges.HistoricalEvent; h != nil && h.GroupID == gid && h.EntityID == item {
		// Undo retains the original line and its less precise historical date.
		matches = h.DateFrom == "" || (h.DateFrom <= observation.At.Date && observation.At.Date <= h.DateTo)
	} else {
		return &ent.NotFoundError{}
	}
	if !matches ||
		(line.OperationKey != "tire.measure" && line.OperationKey != "tire.inspect") {
		return fmt.Errorf("%w: choose a tire inspection or measurement from the observation day", garage.ErrInstallationConflict)
	}
	if line.RoleID != nil {
		role, err := serviceRoles(db, item).Where(equipmentrole.ID(*line.RoleID)).Only(ctx)
		if err != nil {
			return err
		}
		if role.Position != position {
			return fmt.Errorf("%w: the linked measurement and service positions differ", garage.ErrInstallationConflict)
		}
	}
	return compareWheelMeasurementAnswers(line.Answers, observation)
}

func compareWheelMeasurementAnswers(raw string, observation garage.WheelObservation) error {
	var answers map[string]garage.ServiceAnswer
	if err := json.Unmarshal([]byte(raw), &answers); err != nil {
		return err
	}
	key := garage.WheelTread
	if observation.Kind == garage.WheelPressure {
		if observation.Basis != "cold" {
			return nil
		}
		key = "cold_pressure"
	}
	answer, exists := answers[key]
	if !exists {
		return nil
	}
	lineValue, _, lineErr := garage.NormalizeWheelQuantity(observation.Kind, answer.Value, answer.Unit)
	measurement, _, err := garage.NormalizeWheelQuantity(observation.Kind, observation.Value, observation.Unit)
	if lineErr != nil || err != nil || lineValue != measurement {
		return fmt.Errorf("%w: the linked service answer and wheel measurement values differ", garage.ErrInstallationConflict)
	}
	return nil
}

func (r *GarageRepository) writeWheelMeasurement(ctx context.Context, tx *ent.Tx, gid, item, id uuid.UUID, role, tire *uuid.UUID, actor string, in WheelMeasurementInput, now time.Time) (uuid.UUID, error) {
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		create := tx.GarageWheelMeasurement.Create().SetGroupID(gid).SetItemID(item).SetKind(in.Kind).SetCreatedAt(now).SetUpdatedAt(now)
		setWheelObservation(create.Mutation(), in.WheelObservation, role, tire, in.LineID)
		row, err := create.Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	old, err := tx.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid), garagewheelmeasurement.ItemID(item), garagewheelmeasurement.ID(id)).
		WithRole().Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(old.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if in.Kind != old.Kind || !garage.ServiceText(in.Reason, 1000, true) {
		return uuid.Nil, fmt.Errorf("%w: give a correction reason and keep the original measurement kind", garage.ErrInstallationInput)
	}
	update := old.Update().AddRevision(1).SetUpdatedAt(now)
	setWheelObservation(update.Mutation(), in.WheelObservation, role, tire, in.LineID)
	if err := update.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	previous := wheelMeasurementCorrection{
		WheelObservation: readWheelObservation(old), MeasurementID: old.ID, RoleID: old.RoleID, TireID: old.TireID, LineID: old.LineID,
	}
	if old.Edges.Role != nil {
		previous.Position = old.Edges.Role.Position
	}
	before, err := json.Marshal(previous)
	if err != nil {
		return uuid.Nil, err
	}
	after, err := json.Marshal(wheelMeasurementCorrection{
		WheelObservation: in.WheelObservation, MeasurementID: id, RoleID: role, Position: in.Position, TireID: tire, LineID: in.LineID,
	})
	if err != nil {
		return uuid.Nil, err
	}
	_, err = NewCorrection(ctx, tx, gid, item, uuid.Nil, actor, in.Reason, string(before), string(after), now)
	return id, err
}

func setWheelObservation(m *ent.GarageWheelMeasurementMutation, observation garage.WheelObservation, role, tire, line *uuid.UUID) {
	m.SetObservedDate(observation.At.Date)
	m.SetObservedTime(observation.At.Time)
	m.SetObservedOrder(observation.At.Order)
	m.SetRawValue(observation.Value)
	m.SetRawUnit(observation.Unit)
	m.SetBasis(observation.Basis)
	m.SetLocation(observation.Location)
	if role == nil {
		m.ClearRoleID()
	} else {
		m.SetRoleID(*role)
	}
	if tire == nil {
		m.ClearTireID()
	} else {
		m.SetTireID(*tire)
	}
	if line == nil {
		m.ClearLineID()
	} else {
		m.SetLineID(*line)
	}
}

func checkWheelMeasurementLines(ctx context.Context, db *ent.Client, gid uuid.UUID, filters ...predicate.ServiceLine) error {
	rows, err := db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid),
		garagewheelmeasurement.HasLineWith(filters...)).WithRole().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		position := ""
		if role := row.Edges.Role; role != nil {
			position = role.Position
		}
		if err := checkWheelMeasurementLine(ctx, db, gid, row.ItemID, row.LineID, position, readWheelObservation(row)); err != nil {
			return err
		}
	}
	return nil
}
