package stages

import (
	"context"
	_ "embed"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

//go:embed instructions/garage.md
var garageInstructions string

var vehicleFields = []string{"vehicle:modelYear", "vehicle:market", "vehicle:generation", "vehicle:trim", "vehicle:powertrain", "vehicle:drivetrain", "vehicle:paintCode"}

func garageStage() enrich.Definition {
	d := fileDefinition(enrich.StageGarage, ai.FeatureEnrichGarage, garageInstructions, []string{"maintenance_schedule"}, nil)
	d.Owns = append(d.Owns, vehicleFields...)
	d.Tools = []string{itemReadTool, "vehicle_read", "vehicle_recalls", "web_search", pageReadTool, "download"}
	base := d.Inputs
	d.Inputs = func(ctx context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
		in, err := base(ctx, rc)
		if err != nil {
			return in, err
		}
		return rc.GarageInputs(ctx, in)
	}
	d.Converse = func(ctx context.Context, m enrich.Model, d enrich.Definition, rc *enrich.RunContext, in enrich.Inputs) (enrich.Result, enrich.Transcript, enrich.Usage, error) {
		if b := rc.ProfileBlocker(); b != nil {
			return *b, enrich.Transcript{}, enrich.Usage{CostKnown: true}, nil
		}
		return runFiles(ctx, m, d, rc, in)
	}
	return d
}
