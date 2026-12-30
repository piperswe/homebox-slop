package stages

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

func TestValuePrivateSnapshotNeverReachesTheModel(t *testing.T) {
	d := value()
	require.Equal(t, []string{"marketValue"}, d.Owns)
	require.Nil(t, d.FamilyRule)
	item := repo.EntityOut{}
	item.Name = "Lamp"
	item.SerialNumber = "SECRET987"
	item.PurchasePrice = 888.12
	item.Notes = "SECRET987"
	item.PurchaseFrom = "Merchant"
	item.EstimatedMarketValueJustification = "SECRET987"
	in, err := enrich.Project(item, enrich.Projection{Stage: d.Stage, Model: &script{t: t}})
	require.NoError(t, err)
	require.Contains(t, in.Text, "Lamp")
	for _, canary := range []string{"SECRET987", "888.12", "Merchant"} {
		require.NotContains(t, in.Text, canary)
	}
}

func TestValueIdentityFollowsGrants(t *testing.T) {
	rc := &enrich.RunContext{
		Identity: &enrich.Identity{Brand: "Fictum", Model: "Orbit", PartNumber: "HIDDEN", Variant: "HIDDEN", ManufacturerDomain: "HIDDEN"},
		Model:    &script{t: t},
	}
	in, err := value().Inputs(t.Context(), rc)
	require.NoError(t, err)
	require.Contains(t, in.Extra, "Fictum")
	require.Contains(t, in.Extra, "Orbit")
	require.NotContains(t, in.Extra, "HIDDEN")
	rc.Model = &script{t: t, deny: "modelNumber"}
	rc.Guard = enrich.NewGuard("Fictum", "", "", "", nil, nil)
	in, err = value().Inputs(t.Context(), rc)
	require.NoError(t, err)
	require.Empty(t, in.Extra)
}
