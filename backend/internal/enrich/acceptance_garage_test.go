package enrich_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

func TestAcceptance_GarageDescriptionAndSchedule(t *testing.T) {
	g := filesAcceptance(t, "Maintenance schedule")
	g.edit(func(x *repo.EntityUpdate) { x.Quantity = 1 })
	require.NoError(t, g.db.Group.UpdateOneID(g.gid).SetGarageEnabled(true).Exec(g.ctx))
	defs := garage.Definitions()
	kind, _ := defs.Kind("automobile")
	tx, err := g.db.Tx(g.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = g.r.Garage.SaveVehicle(g.ctx, tx, g.gid, g.id, repo.VehicleUpdate{Kind: kind.Key, Capabilities: &kind.Defaults, VIN: "1M8GDM9AXKP042788", ReviewIdentifiers: true}, defs, time.Now())
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	g.settings(func(s *repo.EnrichSettings) {
		s.Sources["fetch"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"garage"}}
		s.Sources[downloadTool] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"garage"}}
	})
	g.in.Stages = []string{identifyStage, "garage"}
	const proof = "https://files.example.com/support"
	g.scripts["garage"] = []aitest.Step{{Tool: readPageTool, Arguments: `{"url":"` + proof + `"}`}}
	g.provider.Respond = func(_ int, b []byte) aitest.Step {
		require.NotContains(t, string(b), "1M8GDM9AXKP042788")
		if aitest.Stage(b) != "garage" || len(g.scripts["garage"]) > 0 {
			return g.respond(0, b)
		}
		match := issuedHandle.FindSubmatch(b)
		if match == nil {
			return aitest.Step{Tool: downloadTool, Arguments: `{"url":"` + manualURL + `","expect":"pdf","category":"maintenance_schedule","title":"Maintenance schedule"}`}
		}
		return resultStep(fmt.Sprintf(`{"state":"verified","reason":"Manufacturer guide","changes":[{"field":"vehicle:modelYear","basis":"manufacturer","value":2024,"source":{"kind":"retrieved","url":"%s"},"note":"Year on cover"}],"files":[{"handle":"%s","category":"maintenance_schedule","title":"Maintenance schedule","source":{"kind":"retrieved","url":"%s"}}]}`, proof, match[1], manualURL))
	}
	run := g.execute(g.start())
	stage := row(run, "garage")
	require.Equal(t, "verified", row(run, "verify").State, row(run, "verify").Reason)
	require.Equal(t, "verified", stage.State, "%s %s", stage.Reason, stage.Decision)
	require.Len(t, g.files(), 1)
	require.Equal(t, "maintenance_schedule", g.files()[0].Category)
	p, err := g.r.Garage.GetVehicle(g.ctx, g.gid, g.id, repo.EntityOut{}, defs, true)
	require.NoError(t, err)
	require.Equal(t, "1M8GDM9AXKP042788", p.Profile.Identifiers.VIN)
	require.Equal(t, new(2024), p.Profile.ModelYear, "%s", stage.Decision)
	_, err = enrich.NewWriter(g.r).Undo(g.ctx, g.gid, g.who.UserID, run.ID)
	require.NoError(t, err)
	require.Empty(t, g.files())
	p, err = g.r.Garage.GetVehicle(g.ctx, g.gid, g.id, repo.EntityOut{}, defs, true)
	require.NoError(t, err)
	require.Nil(t, p.Profile.ModelYear)
}
