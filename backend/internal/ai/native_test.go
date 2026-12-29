package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestManagedGemini(t *testing.T) {
	const model = "google/gemini-embedding-2"
	var calls atomic.Int32
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Model    string
			Provider struct {
				ZDR            bool
				DataCollection string `json:"data_collection"`
			}
		}
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer image-key" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Model != model || !payload.Provider.ZDR || payload.Provider.DataCollection != "deny" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[3,4]}]}`)
	})
	ctx := t.Context()
	scope := addScope(t, rt.db)
	g := &rt.options.TestTargets[0]
	g.Provider, g.Features, g.Data = providerGemini, []string{FeaturePhotos}, []string{FeaturePhotos, fieldQuery, "name"}
	d := testDraft()
	d.Profiles[0] = Profile{ID: "p1", Name: "Images", Connection: "one", Model: model, Operation: opImage, Dimensions: 2, CrossModal: true, Joint: true}
	d.Assignments = map[string]Assignment{FeaturePhotos: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "image-key")
	require.NoError(t, err)
	ev, err := rt.Probe(ctx, scope, v, FeaturePhotos, "p1", true)
	require.NoError(t, err)
	require.Equal(t, supportedStatus, ev.Status)
	require.ElementsMatch(t, []string{opImage, opCrossModal, opJoint}, ev.Signals)
	require.Equal(t, 3, ev.Attempts)
	require.EqualValues(t, 3, calls.Load())
}

func TestManagedWorkersRerank(t *testing.T) {
	var reply atomic.Value
	reply.Store(`{"success":true,"result":{"response":[{"id":1,"score":4},{"id":0,"score":-4}]}}`)
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/run/"+config.WorkersAIRerankModel || r.Header.Get("Authorization") != "Bearer rank-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprint(w, reply.Load())
	})
	rt.deployment.Driver, rt.robust = embeddingDriver, true
	ctx := t.Context()
	scope := addScope(t, rt.db)
	g := &rt.options.TestTargets[0]
	g.Provider, g.Features = providerWorkers, []string{FeatureRerank}
	d := testDraft()
	d.Profiles[0] = Profile{ID: "p1", Name: "Rank", Connection: "one", Model: config.WorkersAIRerankModel, Operation: opRerank, Candidates: 2}
	d.Assignments = map[string]Assignment{FeatureRerank: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "rank-key")
	require.NoError(t, err)
	probe := func() string {
		ev, err := rt.Probe(ctx, scope, v, FeatureRerank, "p1", true)
		require.NoError(t, err)
		return ev.Status
	}
	require.Equal(t, supportedStatus, probe())
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	require.Len(t, plan.Flows, 1)
	v, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
	require.NoError(t, err)
	snap, err := rt.Resolve(ctx, scope)
	require.NoError(t, err)
	binding, err := snap.Lookup(ctx, FeatureRerank, "")
	require.NoError(t, err)
	scores, err := binding.Rerank(ctx, "camera lens", []string{"Unrelated", "Lens"})
	require.NoError(t, err)
	require.InDelta(t, 0.98201379, scores[1], 1e-7)
	require.InDelta(t, 0.01798621, scores[0], 1e-7)
	for _, bad := range []string{
		`{"success":true,"result":{"response":[{"id":0,"score":4}]}}`,
		`{"success":false,"results":[{"id":0,"score":1},{"id":1,"score":2}]}`,
		`{"success":true,"result":{"response":[{"id":1,"score":4},{"id":1,"score":-4}]}}`,
	} {
		reply.Store(bad)
		require.Equal(t, "unsupported", probe())
	}
}
