package enrich

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestGarage_NeverSeesVINOrFrame(t *testing.T) {
	p := repo.VehicleProfileData{VehicleDescription: repo.VehicleDescription{ModelYear: new(2024), Market: "PRIVATE"}, Identifiers: &repo.VehicleIdentifiers{VIN: "SECRET", FrameNumber: "OTHER"}}
	data := string(writerJSON(garageView(p)))
	for _, s := range []string{"PRIVATE", "SECRET", "OTHER"} {
		require.NotContains(t, data, s)
	}
	require.Contains(t, data, "2024")
}
func TestGarage_InvalidDescription(t *testing.T) {
	for _, c := range []Change{{Field: vehicleYear, Value: wj(1750)}, {Field: "vehicle:trim", Value: wj("x\x00")}, {Field: "vehicle:market", Value: wj(strings.Repeat("x", 65))}, {Field: "vehicle:vin", Value: wj("private")}} {
		require.Error(t, patchVehicle(&repo.VehicleDescription{}, c))
	}
}
