package ai

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestInheritedDecisionsDraft(t *testing.T) {
	for _, driver := range []string{"database", embeddingDriver} {
		t.Run(driver, func(t *testing.T) {
			var calls atomic.Int32
			rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/v1/decisions" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = fmt.Fprint(w, `{"answers":{"t0":{"type":"noul","noul":0.9},"t1":{"type":"noul","noul":0.1}}}`)
			})
			ctx := t.Context()
			scope := addScope(t, rt.db)
			g := &rt.policy.Grants[0]
			g.Provider, g.Source, g.Features = providerRouter, sourceKeyless, []string{FeatureTags}
			req, _ := requirement(FeatureTags)
			g.Data = req.Data
			const model = "test/new-classifier"
			rt.deployment = Deployment{Driver: driver, Routes: []LegacyRoute{{Feature: FeatureTags, Provider: providerRouter, Model: model, Available: true, Credential: "none", Vision: true}}}
			rt.legacyEndpoints = map[string]string{FeatureTags + "/" + model: g.Endpoint + "/decisions"}
			draft := Settings{Assignments: map[string]Assignment{FeatureTags: {Mode: ModeInherited}}}
			version, err := rt.SaveDraft(ctx, scope, 0, draft)
			require.NoError(t, err)
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			require.Equal(t, ModeInherited, st.Draft.Assignments[FeatureTags].Mode)
			require.Len(t, st.Draft.Profiles, 1)
			require.Equal(t, model, st.Draft.Profiles[0].Model)
			plan, err := rt.Plan(ctx, scope, version, false)
			require.NoError(t, err)
			require.NotEmpty(t, plan.Blocked)
			require.Zero(t, calls.Load())
			ev, err := rt.Probe(ctx, scope, version, FeatureTags, st.Draft.Profiles[0].ID, true)
			require.NoError(t, err)
			require.Equal(t, supportedStatus, ev.Status)
			require.Contains(t, ev.Signals, "vision")
			require.EqualValues(t, 2, calls.Load())
			plan, err = rt.Plan(ctx, scope, version, false)
			require.NoError(t, err)
			require.Empty(t, plan.Blocked)
			require.Len(t, plan.Flows, 1)
			_, err = rt.Apply(ctx, scope, Approval{Version: version, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
			require.NoError(t, err)
			snap, err := rt.Resolve(ctx, scope)
			require.NoError(t, err)
			b, err := snap.Lookup(ctx, FeatureTags, "")
			require.NoError(t, err)
			require.Equal(t, model, b.Model().Model)
			require.EqualValues(t, 2, calls.Load())
		})
	}
}
