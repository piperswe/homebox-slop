package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

const (
	labelAutomobile = "automobile"
	labelMotorcycle = "motorcycle"
	labelBicycle    = "bicycle"
)

var serviceOperationLabels = map[string]map[string]string{
	"vehicle.inspect": {
		labelAutomobile: "Inspect vehicle", labelMotorcycle: "Inspect vehicle", labelBicycle: "Inspect complete bicycle",
	},
	"vehicle.road_test": {
		labelAutomobile: "Road-test vehicle", labelMotorcycle: "Test-ride motorcycle", labelBicycle: "Test-ride bicycle",
	},
	"drive_motor.replace": {
		labelAutomobile: "Replace traction motor", labelMotorcycle: "Replace traction motor", labelBicycle: "Replace assist motor",
	},
	"frame.inspect": {
		labelMotorcycle: "Inspect frame", labelBicycle: "Inspect frame",
	},
}

func serviceOperationLabel(key string, revision int, kind string) ServiceOperationLabel {
	if revision != 1 {
		return ServiceOperationLabel{}
	}
	label := serviceOperationLabels[key][kind]
	if label == "" {
		return ServiceOperationLabel{}
	}
	return ServiceOperationLabel{DisplayLabel: label, LabelVariant: kind}
}

func serviceVehicleKind(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (string, error) {
	profile, err := db.VehicleProfile.Query().Where(vehicleprofile.HasEntityWith(entity.HasGroupWith(group.ID(gid))), vehicleprofile.EntityID(itemID)).Only(ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return profile.Kind, nil
}

func labelServiceLines(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, lines []ServiceLineView) error {
	kind, err := serviceVehicleKind(ctx, db, gid, itemID)
	if err != nil {
		return err
	}
	for i, line := range lines {
		lines[i].ServiceOperationLabel = serviceOperationLabel(line.OperationKey, line.OperationRevision, kind)
	}
	return nil
}
