package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestPublication(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			rt := mockRuntime(t, driver, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/rerank" {
					w.WriteHeader(404)
					return
				}
				_, _ = fmt.Fprint(w, `{"results":[{"index":0,"relevance_score":0.8},{"index":1,"relevance_score":0.2}]}`)
			})
			rt.robust = true
			rt.deployment.Driver = embeddingDriver
			rt.policy.Grants[0].Features = []string{FeatureRerank}
			scope := addScope(t, rt.db)
			ctx := t.Context()
			d := testDraft()
			d.Profiles[0] = Profile{ID: "p1", Name: "Rank", Model: "Foo", Connection: "one", Operation: opRerank, Candidates: 10}
			d.Assignments = map[string]Assignment{FeatureRerank: {Mode: ModeAssigned, Profile: "p1", Data: []string{fieldQuery, "name"}}}
			_, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			_, err = rt.SetCredential(ctx, scope, 1, "one", "secret")
			require.NoError(t, err)
			impact, err := rt.Plan(ctx, scope, 2, false)
			require.NoError(t, err)
			require.NotEmpty(t, impact.Blocked)
			e, err := rt.Probe(ctx, scope, 2, FeatureRerank, "p1", true)
			require.NoError(t, err)
			require.Equal(t, "supported", e.Status)
			impact, err = rt.Plan(ctx, scope, 2, false)
			require.NoError(t, err)
			require.Empty(t, impact.Blocked)
			in := Approval{Version: 2, Digest: impact.Digest}
			_, err = rt.Apply(ctx, scope, in, false)
			require.ErrorIs(t, err, ErrPolicy)
			in.Approve = []string{impact.Flows[0].Digest}
			_, err = rt.Apply(ctx, scope, in, false)
			require.NoError(t, err)
			_, err = rt.Apply(ctx, scope, in, false)
			require.ErrorIs(t, err, ErrConflict)
			snap, err := rt.Resolve(ctx, scope)
			require.NoError(t, err)
			require.True(t, snap.Managed)
			b, err := snap.Lookup(ctx, FeatureRerank, "")
			require.NoError(t, err)
			_, err = rt.SetCredential(ctx, scope, 3, "one", "two")
			require.NoError(t, err)
			_, err = rt.Probe(ctx, scope, 4, FeatureRerank, "p1", true)
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 4, false)
			require.NoError(t, err)
			require.False(t, impact.Flows[0].Changed)
			require.Empty(t, impact.Rebuild)
			_, err = rt.Apply(ctx, scope, Approval{Version: 4, Digest: impact.Digest}, false)
			require.NoError(t, err)
			require.ErrorIs(t, b.check(ctx), ErrConflict)
			snap, err = rt.Resolve(ctx, scope)
			require.NoError(t, err)
			newBinding, err := snap.Lookup(ctx, FeatureRerank, "")
			require.NoError(t, err)
			require.Equal(t, b.FlowID(), newBinding.FlowID())
			_, err = rt.Disable(ctx, scope, 5, "one")
			require.NoError(t, err)
			require.ErrorIs(t, newBinding.check(ctx), ErrPolicy)
			rt.policy.Enabled = false
			snap, err = rt.Resolve(ctx, scope)
			require.ErrorIs(t, err, ErrPolicy)
			require.True(t, snap.Managed)
		})
	}
}

func TestStagedPlan(t *testing.T) {
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		data := []any{}
		for i := range req.Input {
			data = append(data, map[string]any{"index": i, "embedding": []int{1, 2}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	})
	rt.deployment.Driver = embeddingDriver
	ctx := t.Context()
	scope := addScope(t, rt.db)
	_, err := rt.SaveDraft(ctx, scope, 0, testDraft())
	require.NoError(t, err)
	_, err = rt.SetCredential(ctx, scope, 1, "one", "test")
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, 2, FeatureSearch, "p1", true)
	require.NoError(t, err)
	plan, err := rt.Plan(ctx, scope, 2, false)
	require.NoError(t, err)
	require.Contains(t, plan.Blocked, "index/unavailable")
	rt.index = func(context.Context, *sql.Tx, uuid.UUID, Settings) error { return nil }
	plan, err = rt.Plan(ctx, scope, 2, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	_, err = rt.Apply(ctx, scope, Approval{Version: 2, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
	require.NoError(t, err)
	st, err := rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	require.Zero(t, st.ActiveRevision)
	require.EqualValues(t, 3, st.PendingRevision)
	snap, epoch, err := rt.claimBuild(ctx)
	require.NoError(t, err)
	// A crashed worker loses its lease. Restart with an empty process-local
	// runtime over the same persistent store, without sleeping in the test.
	first, err := snap.Lookup(ctx, FeatureSearch, "")
	require.NoError(t, err)
	restarted := NewRuntime(NewStore(rt.db, rt.policy), rt.limits)
	restarted.deployment = rt.deployment
	restarted.index = rt.index
	now := rt.now().Add(2 * time.Minute)
	restarted.now = func() time.Time { return now }
	recovered, current, err := restarted.claimBuild(ctx)
	require.NoError(t, err)
	require.Equal(t, epoch, current)
	require.NotEqual(t, snap.lease, recovered.lease)
	require.ErrorIs(t, first.check(ctx), ErrConflict)
	require.ErrorIs(t, rt.activateBuild(ctx, snap, epoch, JobProgress{}), ErrConflict)
	require.NoError(t, restarted.activateBuild(ctx, recovered, current, JobProgress{}))
	rt = restarted
	st, err = rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	generation := st.Active.Spaces[FeatureSearch].Generation
	ready, err := rt.Administration(ctx, scope)
	require.NoError(t, err)
	require.True(t, ready.CanRebuild)
	// An unrelated disabled assignment must fail the precheck even when
	// the text index itself is usable.
	st.Active.Assignments[FeatureTags] = Assignment{Mode: ModeAssigned, Profile: "unavailable"}
	require.ErrorIs(t, rt.buildReady(ctx, rt.db, scope, st.Active, st.ActiveRevision, st.Disabled), ErrPolicy)
	rotated, err := rt.SetCredential(ctx, scope, st.Version, "one", "rotated")
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, rotated, FeatureSearch, "p1", true)
	require.NoError(t, err)
	plan, err = rt.Plan(ctx, scope, rotated, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	require.Empty(t, plan.Rebuild)
	_, err = rt.Apply(ctx, scope, Approval{Version: rotated, Digest: plan.Digest}, false)
	require.NoError(t, err)
	st, err = rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	require.Equal(t, generation, st.Active.Spaces[FeatureSearch].Generation)
	require.Zero(t, st.PendingRevision)
	st, err = rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	v, err := rt.Disable(ctx, scope, st.Version, "one")
	require.NoError(t, err)
	for _, action := range []string{"repair", "rebuild"} {
		_, err = rt.Command(ctx, scope, JobCommand{Version: v, Action: action, Key: action})
		require.ErrorIs(t, err, ErrPolicy)
	}
	st, err = rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	require.Zero(t, st.PendingRevision)
	require.Contains(t, st.Disabled, "one")
	// A change to another embedding model may stage reactivation only
	// after fresh approval. The active revision stays fenced throughout.
	d := st.Draft
	d.Connections[0].Enabled = true
	d.Profiles[0].Model = "Bar"
	v, err = rt.SaveDraft(ctx, scope, v, d)
	require.NoError(t, err)
	_, err = rt.secret(ctx, rt.db, scope.Group, st.Active.Connections[0], rt.policy.Grants[0])
	require.ErrorIs(t, err, ErrPolicy)
	v, err = rt.SetCredential(ctx, scope, v, "one", "replacement")
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, v, FeatureSearch, "p1", true)
	require.NoError(t, err)
	plan, err = rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	in := Approval{Version: v, Digest: plan.Digest}
	_, err = rt.Apply(ctx, scope, in, false)
	require.ErrorIs(t, err, ErrPolicy)
	in.Approve = []string{plan.Flows[0].Digest}
	v, err = rt.Apply(ctx, scope, in, false)
	require.NoError(t, err)
	snap, epoch, err = rt.claimBuild(ctx)
	require.NoError(t, err)
	b, err := snap.Lookup(ctx, FeatureSearch, "")
	require.NoError(t, err)
	active, err := rt.Resolve(ctx, scope)
	require.NoError(t, err)
	_, err = active.Lookup(ctx, FeatureSearch, "")
	require.ErrorIs(t, err, ErrPolicy)
	_, err = rt.Disable(ctx, scope, v, "one")
	require.NoError(t, err)
	require.Error(t, b.check(ctx))
	require.Error(t, rt.activateBuild(ctx, snap, epoch, JobProgress{}))
}

func TestIndexWriteFencesAreIndependent(t *testing.T) {
	s := testDraft()
	s.Profiles = append(s.Profiles, Profile{ID: "vision", Connection: "other"})
	s.Assignments[FeaturePhotos] = Assignment{Mode: ModeAssigned, Profile: "vision"}
	disabled := []string{"other"}
	require.NoError(t, s.checkIndexConnections(disabled, false, FeatureSearch))
	require.ErrorIs(t, s.checkIndexConnections(disabled, false, FeaturePhotos, FeatureRegions), ErrPolicy)
	require.ErrorIs(t, s.checkIndexConnections(disabled, true, FeatureSearch, FeaturePhotos, FeatureRegions), ErrPolicy)
}
