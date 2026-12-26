package repo

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
)

func validateRestoredWheels(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) error {
	if err := validateWheelInstallations(ctx, db, gid, states); err != nil {
		return err
	}
	rows, err := wheelItems(db, gid).WithItem(func(q *ent.EntityQuery) { q.WithVehicleProfile() }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := serviceItem(ctx, db, gid, row.ItemID); err != nil {
			return err
		}
		if row.Edges.Item.Edges.VehicleProfile != nil {
			return ErrVehicleIneligible
		}
		spec := readWheelSpec(row)
		canonical, err := garage.NormalizeWheelSpec(spec, serviceRestoredLastDay)
		if err != nil {
			return err
		}
		if !slices.Equal(spec.Positions, canonical.Positions) {
			return fmt.Errorf("%w: a restored wheel set has invalid coverage", garage.ErrInstallationInput)
		}
	}
	return validateRestoredWheelMeasurements(ctx, db, gid, states)
}

func validateRestoredWheelMeasurements(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) error {
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	rows, err := db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid)).WithRole().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := validateRestoredWheelMeasurement(ctx, db, gid, timeline, row); err != nil {
			return err
		}
	}
	return nil
}

func validateRestoredWheelMeasurement(ctx context.Context, db *ent.Client, gid uuid.UUID, timeline wheelTimeline, row *ent.GarageWheelMeasurement) error {
	item, err := serviceItem(ctx, db, gid, row.ItemID)
	if err != nil {
		return err
	}
	observation := readWheelObservation(row)
	if err := observation.Validate(serviceRestoredLastDay); err != nil {
		return err
	}
	if err := checkVisitDate(item, observation.At.Date, serviceRestoredLastDay); err != nil {
		return err
	}
	position := ""
	if role := row.Edges.Role; role != nil {
		if role.EntityID != row.ItemID || role.Component != garage.TireKind || !knownWheelPosition(role.Position) {
			return fmt.Errorf("%w: invalid measurement role", garage.ErrInstallationInput)
		}
		position = role.Position
	} else if kind := timeline.specs[row.ItemID].Kind; kind != garage.TireKind && kind != garage.WheelKind {
		return fmt.Errorf("%w: a vehicle or set measurement needs a wheel position", garage.ErrInstallationInput)
	}
	if err := checkWheelMeasurementFitment(timeline, row); err != nil {
		return err
	}
	return checkWheelMeasurementLine(ctx, db, gid, row.ItemID, row.LineID, position, observation)
}

func validateWheelMeasurementFitments(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) error {
	rows, err := db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid), garagewheelmeasurement.TireIDNotNil()).WithRole().All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := checkWheelMeasurementFitment(timeline, row); err != nil {
			return err
		}
	}
	return nil
}

func checkWheelMeasurementFitment(timeline wheelTimeline, row *ent.GarageWheelMeasurement) error {
	if row.TireID == nil {
		return nil
	}
	at := readWheelObservation(row).At
	position, found := timeline.positionOf(*row.TireID, row.ItemID, at, true)
	if !found || row.Edges.Role == nil || row.Edges.Role.Position != position || timeline.specs[*row.TireID].Kind != garage.TireKind {
		return fmt.Errorf("%w: the new fitment excludes a recorded tire measurement", garage.ErrInstallationConflict)
	}
	return nil
}
