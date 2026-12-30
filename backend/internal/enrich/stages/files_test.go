package stages

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestDocuments_OwnsTechnicalCategoriesOnly(t *testing.T) {
	d := documents()
	require.Len(t, d.Owns, 20)
	require.Contains(t, d.Owns, "attachment:manual")
	for _, k := range []string{"driver", "firmware", "receipt", "warranty"} {
		require.NotContains(t, d.Owns, "attachment:"+k)
	}
}

func TestDrivers_OwnsSoftwareCategoriesAndManifest(t *testing.T) {
	d := drivers()
	require.Len(t, d.Owns, 9)
	require.Contains(t, d.Owns, "manifest:drivers")
	require.Contains(t, d.Owns, "link:software")
}

func TestDocuments_BlockedAtFamilyLevel(t *testing.T) {
	_, b := spec.Next(map[spec.Stage]spec.State{spec.StageIdentify: spec.StateVerified}, &spec.Identity{Level: "family"}, nil, nil)
	require.Contains(t, b, spec.StageDocuments)
}

func TestDrivers_FamilyRuleSharedDriversRuns(t *testing.T) {
	s, _ := spec.Next(map[spec.Stage]spec.State{spec.StageIdentify: spec.StateVerified}, &spec.Identity{Level: "family", Brand: "A", Model: "X", FamilySharesDrivers: true}, nil, nil)
	require.Contains(t, s, spec.StageDrivers)
}

func TestDrivers_ModelCannotProposeManifest(t *testing.T) {
	require.NotContains(t, string(drivers().Schema), "technical_reference")
}

func TestDocuments_InputsNameOnlyEnrichmentFiles(t *testing.T) {
	b := documents().Files([]repo.EnrichAttachment{{Category: "manual", Title: "secret", Filename: "secret", SHA256: "abc", ByEnrichment: true}, {Category: "technical_reference", Basis: "manifest"}, {Category: "manual", Link: true, Path: "secret"}}, repo.EnrichSettings{})
	require.JSONEq(t, `[{"category":"manual"},{"category":"manual","sha256":"abc"}]`, string(b))
}

func TestDocuments_NoSerialInInputs(t *testing.T) {
	rc := &enrich.RunContext{Identity: &enrich.Identity{Conflicts: []spec.Conflict{{Current: "SECRET"}}}}
	in, err := documents().Inputs(t.Context(), rc)
	require.NoError(t, err)
	require.NotContains(t, in.Extra, "SECRET")
	require.NotContains(t, in.Extra, rc.Settings.ProductPolicy("documents"))
	require.Nil(t, rc.Item.Values)
}

func TestDocuments_SettleNeedsAFileForVerified(t *testing.T) {
	d := documents()
	rc := &enrich.RunContext{}
	r := enrich.Result{State: spec.StateVerified}
	require.Equal(t, spec.StateUnresolved, enrich.PlanFiles(rc, d, r, nil).State)
	require.Equal(t, spec.StateVerified, enrich.PlanFiles(rc, d, r, []repo.EnrichAttachment{{Category: "manual"}}).State)
}

func TestDrivers_SettleRules(t *testing.T) {
	for status, state := range map[string]spec.State{"retry": spec.StateRetry, "revision_needed": spec.StateUnresolved, "built_in": spec.StateUnresolved} {
		r := enrich.Result{State: spec.StateNotApplicable, Platforms: []spec.PlatformStatus{{Platform: "linux", Architecture: "any", Status: status}}}
		require.Equal(t, state, enrich.PlanFiles(&enrich.RunContext{}, drivers(), r, nil).State)
	}
}

func TestFileInputs_PrivateInventory(t *testing.T) {
	d := documents()
	base := repo.EnrichSettings{}
	a := repo.EnrichAttachment{Category: "manual", Link: true, Path: "https://example.com/one"}
	public, private := enrich.FileInputs(d, []repo.EnrichAttachment{a}, base)
	a.Path = "https://example.com/two"
	public2, private2 := enrich.FileInputs(d, []repo.EnrichAttachment{a}, base)
	require.Equal(t, public, public2)
	require.NotEqual(t, private, private2)
	require.NotContains(t, string(private2), "example.com")
	a.Category = "datasheet"
	_, private3 := enrich.FileInputs(d, []repo.EnrichAttachment{a}, base)
	require.NotEqual(t, private2, private3)
	base.Sources = map[string]repo.EnrichSourceConfig{"download": {Enabled: true, Stages: []string{"documents"}}}
	_, private4 := enrich.FileInputs(d, []repo.EnrichAttachment{a}, base)
	require.NotEqual(t, private3, private4)
}

func TestDrivers_ReleaseNotesCannotArchivePlatform(t *testing.T) {
	rc := &enrich.RunContext{Identity: &enrich.Identity{Brand: "Fixture", Model: "X10"}, Settings: repo.EnrichSettings{TrustedDomains: []string{"example.com"}}, FromCache: &enrich.ProductFindings{
		Files:     []enrich.CachedFile{{Category: "release_notes", SHA256: "abc", URL: "https://example.com/notes"}},
		Platforms: []spec.PlatformStatus{{Status: "archived", Platform: "linux", Architecture: "any", SHA256: "abc"}},
	}}
	p := enrich.PlanFiles(rc, drivers(), enrich.Result{State: spec.StateVerified}, nil)
	require.Equal(t, "unavailable", p.Platforms[0].Status)
	require.Empty(t, p.Platforms[0].SHA256)
}
