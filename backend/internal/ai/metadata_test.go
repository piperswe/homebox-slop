package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestMetadataPrecedence(t *testing.T) {
	db := fixtureDB(t, config.DriverSqlite3)
	scope := addScope(t, db)
	rt := NewRuntime(NewStore(db, Policy{Enabled: true, Grants: []Grant{testGrant()}}), embed.NewInferenceLimits(2))
	ctx := t.Context()
	_, err := rt.SaveDraft(ctx, scope, 0, testDraft())
	require.NoError(t, err)
	require.NoError(t, rt.importMetadata(ctx, []byte(`{"version":1,"models":[{"provider":"openai","model":"Example/Arbitrary","operation":"embeddings","fields":{"query":"unsupported","contextLength":"2048"}}]}`)))
	require.Error(t, rt.importMetadata(ctx, []byte(`{"version":1,"models":[]}`)))
	_, err = rt.SetOverride(ctx, scope, 1, "p1", fieldQuery, "unknown", "pending verification")
	require.NoError(t, err)
	evidence := []Evidence{{Profile: "p1", Status: supportedStatus, Signals: []string{fieldQuery}}}
	facts := func() map[string]Annotation {
		st, err := rt.Read(ctx, scope.Group)
		require.NoError(t, err)
		result, err := rt.ModelFacts(ctx, scope, st.Draft, evidence)
		require.NoError(t, err)
		return result["p1"]
	}
	f := facts()
	require.Equal(t, "override", f[fieldQuery].Source)
	require.Equal(t, supportedStatus, f[fieldQuery].Upstream)
	require.Equal(t, "2048", f["contextLength"].Value)
	_, err = rt.SetOverride(ctx, scope, 2, "p1", fieldQuery, "", "clear override")
	require.NoError(t, err)
	require.Equal(t, "probe", facts()[fieldQuery].Source)
	evidence = nil
	require.Equal(t, "unsupported", facts()[fieldQuery].Value)
}
