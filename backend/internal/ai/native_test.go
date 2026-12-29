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

// The SDK relay must forward the OpenRouter routing object unchanged and
// send exactly one request for each rerank call.
func TestManagedRouterRerank(t *testing.T) {
	const model = "cohere/rerank-5-fast"
	type request struct {
		Model     string
		Query     string
		Documents []string
		TopN      int `json:"top_n"`
		Provider  struct {
			ZDR            *bool
			DataCollection string `json:"data_collection"`
			AllowFallbacks *bool  `json:"allow_fallbacks"`
		}
	}
	var calls atomic.Int32
	var status atomic.Int32
	var reply atomic.Value
	sent := make(chan request, 8)
	const good = `{"id":"gen-1","model":"rerank-5-fast","provider":"Cohere","results":[{"index":1,"relevance_score":0.1,"document":{"text":"b"}},{"index":0,"relevance_score":0.9}],"usage":{"cost":0.000025,"search_units":1}}`
	reply.Store(good)
	status.Store(http.StatusOK)
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body request
		if r.URL.Path != "/v1/rerank" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer rank-key" || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		sent <- body
		w.WriteHeader(int(status.Load()))
		_, _ = fmt.Fprint(w, reply.Load())
	})
	rt.deployment.Driver, rt.robust = embeddingDriver, true
	ctx := t.Context()
	scope := addScope(t, rt.db)
	g := &rt.options.TestTargets[0]
	g.Provider, g.Features = providerRouter, []string{FeatureRerank}
	d := testDraft()
	d.Profiles[0] = Profile{ID: "p1", Name: "Rank", Connection: "one", Model: model, Operation: opRerank, Candidates: 20}
	d.Assignments = map[string]Assignment{FeatureRerank: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "rank-key")
	require.NoError(t, err)
	probe := func() Evidence {
		ev, err := rt.Probe(ctx, scope, v, FeatureRerank, "p1", true)
		require.NoError(t, err)
		return ev
	}
	ev := probe()
	require.Equal(t, supportedStatus, ev.Status)
	require.Equal(t, 1, ev.Attempts)
	require.Equal(t, []string{"scores"}, ev.Signals)
	require.EqualValues(t, 1, calls.Load())
	body := <-sent
	require.Equal(t, model, body.Model)
	require.Equal(t, "square", body.Query)
	require.Equal(t, []string{"white square", "blue circle"}, body.Documents)
	require.Equal(t, 2, body.TopN)
	require.True(t, *body.Provider.ZDR)
	require.Equal(t, "deny", body.Provider.DataCollection)
	require.False(t, *body.Provider.AllowFallbacks)

	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	v, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
	require.NoError(t, err)
	snap, err := rt.Resolve(ctx, scope)
	require.NoError(t, err)
	binding, err := snap.Lookup(ctx, FeatureRerank, "")
	require.NoError(t, err)
	// A blank document reaches the provider exactly as the caller wrote it.
	scores, err := binding.Rerank(ctx, "lens", []string{"Lens", ""})
	require.NoError(t, err)
	require.Equal(t, map[int]float64{0: 0.9, 1: 0.1}, scores)
	require.Equal(t, []string{"Lens", ""}, (<-sent).Documents)
	require.EqualValues(t, 2, calls.Load())

	for _, bad := range []string{
		`{"results":[{"index":0,"relevance_score":0.9}]}`,
		`{"results":[{"index":0,"relevance_score":0.9},{"index":1,"relevance_score":1.5}]}`,
		`{"results":[{"index":0,"relevance_score":0.9},{"index":0,"relevance_score":0.2}]}`,
	} {
		reply.Store(bad)
		require.Equal(t, "unsupported", probe().Status)
	}
	reply.Store(good)
	for code, want := range map[int]string{http.StatusInternalServerError: "unavailable", http.StatusUnauthorized: "authentication"} {
		before := calls.Load()
		status.Store(int32(code))
		ev = probe()
		require.Equal(t, want, ev.Status)
		require.Equal(t, 1, ev.Attempts)
		require.Equal(t, before+1, calls.Load())
	}
}
