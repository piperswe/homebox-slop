package enrich

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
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

func vehicleFixture(f *writerFixture) Change {
	f.Helper()
	require.NoError(f.T, f.db.Group.UpdateOneID(f.GroupID).SetGarageEnabled(true).Exec(f.Context))
	f.edit(func(u *repo.EntityUpdate) { u.Quantity = 1 })
	defs := garage.Definitions()
	kind, _ := defs.Kind("automobile")
	tx, err := f.db.Tx(f.Context)
	require.NoError(f.T, err)
	defer func() { _ = tx.Rollback() }()
	_, err = f.Repos.Garage.SaveVehicle(f.Context, tx, f.GroupID, f.EntityID, repo.VehicleUpdate{Kind: kind.Key, Capabilities: &kind.Defaults, VIN: "1M8GDM9AXKP042788", ReviewIdentifiers: true}, defs, time.Now())
	require.NoError(f.T, err)
	require.NoError(f.T, tx.Commit())
	f.snapshot()
	f.def = answerDefinition(StageGarage)
	f.native.revision = 1
	url := "https://maker.example.test/spec"
	f.Retrieved.Fetched(url)
	return Change{Field: vehicleYear, Value: wj(2024), Basis: brandField, Note: "Model year on cover", Source: Evidence{Kind: listingEvidence, URL: url}}
}

func TestGarageRule_RevisionConflictAsks(t *testing.T) {
	writerTest(t, StageGarage, false, func(f *writerFixture) {
		c := vehicleFixture(f)
		f.native.revision = 0
		d := f.apply(c)
		require.Empty(f.T, d.Applied)
		require.Len(f.T, d.Asked, 1)
		qs := f.questions()
		require.Len(f.T, qs, 1)
		require.Equal(f.T, "vehicle:conflict", qs[0].Subject)
		_, err := f.Answer(WithGaragePermission(f.Context, false), f.GroupID, f.uid, qs[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.ErrorIs(f.T, err, repo.ErrVehicleIneligible)
		require.Len(f.T, f.questions(), 1)
		_, err = f.Answer(WithGaragePermission(f.Context, true), f.GroupID, f.uid, qs[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.NoError(f.T, err)
	})
}

func TestGarageRule_VehicleChangedDuringResearch(t *testing.T) {
	writerTest(t, StageGarage, false, func(f *writerFixture) {
		c := vehicleFixture(f)
		// The schedule and description were researched for a 2020 vehicle;
		// the profile no longer says so.
		f.native.tuple.Year = 2020
		d := f.apply(c)
		require.Empty(f.T, d.Applied)
		require.Empty(f.T, d.Asked)
		require.Empty(f.T, f.questions())
		detail, err := f.Repos.Garage.GetVehicle(f.Context, f.GroupID, f.EntityID, repo.EntityOut{}, garage.Definitions(), true)
		require.NoError(f.T, err)
		require.Nil(f.T, detail.Profile.ModelYear)
	})
}

func TestGarageRule_CorrectsItsOwnModelYear(t *testing.T) {
	writerTest(t, StageGarage, false, func(f *writerFixture) {
		c := vehicleFixture(f)
		require.Len(f.T, f.apply(c).Applied, 1)
		// Enrichment wrote 2024 and no member touched it, so a correction
		// needs no question.
		f.native.revision, f.native.tuple.Year = 2, 2024
		c.Value = wj(2025)
		d := f.apply(c)
		require.Empty(f.T, d.Asked)
		require.Len(f.T, d.Applied, 1)
	})
}

func TestGarageRule_IdentifiersPreserved(t *testing.T) {
	writerTest(t, StageGarage, false, func(f *writerFixture) {
		c := vehicleFixture(f)
		require.Len(f.T, f.apply(c).Applied, 1)
		detail, err := f.Repos.Garage.GetVehicle(f.Context, f.GroupID, f.EntityID, repo.EntityOut{}, garage.Definitions(), true)
		require.NoError(f.T, err)
		require.Equal(f.T, new(2024), detail.Profile.ModelYear)
		require.Equal(f.T, "1M8GDM9AXKP042788", detail.Profile.Identifiers.VIN)
	})
}

func TestGarageRule_AccessRechecked(t *testing.T) {
	for _, reason := range []string{"workload", "disabled", "stopped"} {
		t.Run(reason, func(t *testing.T) {
			writerTest(t, StageGarage, false, func(f *writerFixture) {
				c := vehicleFixture(f)
				expected := repo.ErrVehicleIneligible
				switch reason {
				case "workload":
					expected = repo.ErrEnrichAccessRevoked
					require.NoError(f.T, f.db.EnrichBatch.UpdateOneID(f.BatchID).SetCredentialKind(reason).Exec(f.Context))
				case "disabled":
					require.NoError(f.T, f.db.Group.UpdateOneID(f.GroupID).SetGarageEnabled(false).Exec(f.Context))
				case "stopped":
					f.stop = true
					expected = repo.ErrGarageEmergencyStop
				}
				_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, Result{State: StateVerified, Changes: []Change{c}})
				require.ErrorIs(f.T, err, expected)
				require.Empty(f.T, f.questions())
			})
		})
	}
}
