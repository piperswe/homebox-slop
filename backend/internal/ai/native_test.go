package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// workers answers one Workers AI model at its own path. A status other than
// zero refuses the request the way the provider reports an error.
type workers struct {
	model  string
	reply  atomic.Value
	status atomic.Int32
	code   atomic.Int32
	calls  atomic.Int32
	sent   chan map[string]any
}

func (m *workers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.calls.Add(1)
	var body map[string]any
	if r.URL.Path != "/v1/run/"+m.model || r.Header.Get("Authorization") != "Bearer workers-key" || json.NewDecoder(r.Body).Decode(&body) != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	select {
	case m.sent <- body:
	default:
	}
	if status := m.status.Load(); status != 0 {
		w.WriteHeader(int(status))
		_, _ = fmt.Fprintf(w, `{"success":false,"errors":[{"code":%d,"message":"private upstream text"}],"result":null}`, m.code.Load())
		return
	}
	_, _ = fmt.Fprint(w, m.reply.Load())
}

func (m *workers) refuse(status, code int) {
	m.status.Store(int32(status))
	m.code.Store(int32(code))
}

func workersRuntime(t *testing.T, feature string, p Profile) (*Runtime, Scope, *workers, func() Evidence) {
	t.Helper()
	mock := &workers{model: p.Model, sent: make(chan map[string]any, 1)}
	rt := mockRuntime(t, config.DriverSqlite3, mock.ServeHTTP)
	rt.deployment.Driver, rt.robust = embeddingDriver, true
	ctx := t.Context()
	scope := addScope(t, rt.db)
	g := &rt.options.TestTargets[0]
	g.Provider, g.Features = providerWorkers, []string{feature}
	d := testDraft()
	d.Profiles[0] = p
	d.Assignments = map[string]Assignment{feature: {Mode: ModeAssigned, Profile: p.ID, Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	_, err = rt.SetCredential(ctx, scope, v, "one", "workers-key")
	require.NoError(t, err)
	return rt, scope, mock, func() Evidence {
		st, err := rt.Read(ctx, scope.Group)
		require.NoError(t, err)
		ev, err := rt.Probe(ctx, scope, st.Version, feature, p.ID, true)
		require.NoError(t, err)
		raw, err := json.Marshal(ev)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "private upstream text")
		return ev
	}
}

func TestManagedWorkersRerank(t *testing.T) {
	for _, model := range []string{config.WorkersAIRerankModel, "@cf/baai/bge-reranker-base-v2"} {
		t.Run(model, func(t *testing.T) {
			p := Profile{ID: "p1", Name: "Rank", Connection: "one", Model: model, Operation: opRerank, Candidates: 2}
			rt, scope, mock, probe := workersRuntime(t, FeatureRerank, p)
			mock.reply.Store(`{"success":true,"result":{"response":[{"id":1,"score":4},{"id":0,"score":-4}]}}`)
			ctx := t.Context()
			ev := probe()
			require.Equal(t, supportedStatus, ev.Status)
			require.Zero(t, ev.HTTPStatus)
			require.Empty(t, ev.Detail)
			sent, err := json.Marshal(<-mock.sent)
			require.NoError(t, err)
			require.JSONEq(t, `{"query":"square","top_k":2,"contexts":[{"text":"white square"},{"text":"blue circle"}]}`, string(sent))
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			plan, err := rt.Plan(ctx, scope, st.Version, false)
			require.NoError(t, err)
			require.Empty(t, plan.Blocked)
			require.Len(t, plan.Flows, 1)
			_, err = rt.Apply(ctx, scope, Approval{Version: st.Version, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
			require.NoError(t, err)
			snap, err := rt.Resolve(ctx, scope)
			require.NoError(t, err)
			binding, err := snap.Lookup(ctx, FeatureRerank, "")
			require.NoError(t, err)
			// The documented reply has no envelope. The REST API adds one.
			for _, good := range []string{
				`{"success":true,"result":{"response":[{"id":1,"score":4},{"id":0,"score":-4}]}}`,
				`{"response":[{"id":1,"score":4},{"id":0,"score":-4}]}`,
			} {
				mock.reply.Store(good)
				scores, err := binding.Rerank(ctx, "camera lens", []string{"Unrelated", "Lens"})
				require.NoError(t, err)
				require.InDelta(t, 0.98201379, scores[1], 1e-7)
				require.InDelta(t, 0.01798621, scores[0], 1e-7)
			}
			refused := func(status, code int, want, detail string) {
				mock.refuse(status, code)
				ev := probe()
				require.Equal(t, want, ev.Status, status)
				require.Equal(t, detail, ev.Detail, status)
				require.Equal(t, status, ev.HTTPStatus)
			}
			refused(http.StatusBadRequest, 5007, "unavailable", "model_not_found")
			refused(http.StatusNotFound, 3042, "unavailable", "model_not_found")
			refused(http.StatusForbidden, 5016, "authentication", "access")
			refused(http.StatusGone, 5028, "unavailable", "deprecated")
			refused(http.StatusBadGateway, 0, "unavailable", "http_error")
			mock.refuse(0, 0)
			for _, bad := range []string{
				`{"success":true,"result":{"response":[{"id":0,"score":4}]}}`,
				`{"success":false,"result":{"response":[{"id":0,"score":1},{"id":1,"score":2}]}}`,
				`{"success":true,"result":{"response":[{"id":1,"score":4},{"id":1,"score":-4}]}}`,
				`{"success":true}`,
				`[]`,
			} {
				mock.reply.Store(bad)
				ev := probe()
				require.Equal(t, "unsupported", ev.Status, bad)
				require.Equal(t, "invalid_response", ev.Detail)
				require.Zero(t, ev.HTTPStatus)
			}
			// A rate limit also pauses later requests, so it is tested last.
			refused(http.StatusTooManyRequests, 3040, "quota", "limit")
		})
	}
}

// A model the compatible endpoint does not serve is reached at its own path.
func TestManagedWorkersEmbedding(t *testing.T) {
	const model = "@cf/google/embeddinggemma-2"
	vectors := func(n, dimensions int, wrap bool) string {
		type datum struct {
			Index     int   `json:"index"`
			Embedding []any `json:"embedding"`
		}
		var data []datum
		for i := range n {
			data = append(data, datum{i, fakeVector(fmt.Sprint(i), dimensions)})
		}
		var reply any = map[string]any{"object": "list", "model": model, "data": data, "usage": map[string]int{"prompt_tokens": 4, "total_tokens": 4}}
		if wrap {
			reply = map[string]any{"success": true, "errors": []any{}, "result": reply}
		}
		raw, _ := json.Marshal(reply)
		return string(raw)
	}
	p := Profile{ID: "p1", Name: "Text", Connection: "one", Model: model, Operation: opEmbed, Format: formatNative, Dimensions: 768, OmitDimensions: true, BatchSize: 1}
	_, _, mock, probe := workersRuntime(t, FeatureSearch, p)
	for _, wrap := range []bool{true, false} {
		mock.reply.Store(vectors(1, 768, wrap))
		ev := probe()
		require.Equal(t, supportedStatus, ev.Status)
		require.Equal(t, 768, ev.Dimensions)
		require.Equal(t, 3, ev.Attempts)
	}
	require.Equal(t, map[string]any{"input": []any{"white square"}}, <-mock.sent)
	mock.reply.Store(vectors(1, 256, true))
	ev := probe()
	require.Equal(t, "unsupported", ev.Status)
	require.Equal(t, "invalid_response", ev.Detail)
	mock.reply.Store(strings.Replace(vectors(1, 768, true), model, "@cf/other/model", 1))
	require.Equal(t, "unsupported", probe().Status)
	mock.refuse(http.StatusBadRequest, 5007)
	ev = probe()
	require.Equal(t, "unavailable", ev.Status)
	require.Equal(t, "model_not_found", ev.Detail)
	require.Equal(t, http.StatusBadRequest, ev.HTTPStatus)

	// A requested size is sent, and the reply must have exactly that size.
	p.Dimensions, p.OmitDimensions, p.BatchSize = 256, false, 2
	_, _, mock, probe = workersRuntime(t, FeatureSearch, p)
	mock.reply.Store(vectors(2, 256, true))
	// The query is one text. The fixture returns two vectors for it.
	require.Equal(t, "unsupported", probe().Status)
	require.Equal(t, map[string]any{"input": []any{"white square"}, "dimensions": 256.0}, <-mock.sent)
}

func TestRequestFormats(t *testing.T) {
	g := testTarget()
	g.Provider = providerWorkers
	p := Profile{ID: "p1", Name: "Text", Connection: "one", Model: "@cf/qwen/qwen3-embedding-0.6b", Operation: opEmbed, Dimensions: 8, BatchSize: 1}
	b := Binding{route: route{target: g, profile: p}}
	path, err := b.endpoint()
	require.NoError(t, err)
	require.Equal(t, g.Endpoint+"/v1/embeddings", path)
	require.NoError(t, validateOptions(p, g))
	p.Format = formatNative
	b.profile = p
	path, err = b.endpoint()
	require.NoError(t, err)
	require.Equal(t, g.Endpoint+"/run/"+p.Model, path)
	require.NoError(t, validateOptions(p, g))
	p.QueryTask = "search_query"
	require.ErrorIs(t, validateOptions(p, g), ErrInvalid)
	p.QueryTask, p.Format = "", "other"
	require.ErrorIs(t, validateOptions(p, g), ErrInvalid)
	// A format belongs to one operation of one provider.
	rank := Profile{ID: "p1", Name: "Rank", Connection: "one", Model: "@cf/vendor/rank", Operation: opRerank, Candidates: 2, Format: formatNative}
	require.ErrorIs(t, validateOptions(rank, g), ErrInvalid)
	g.Provider, p.Format = providerRouter, formatNative
	require.ErrorIs(t, validateOptions(p, g), ErrInvalid)
}

// The translator must preserve the OpenRouter routing object unchanged and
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

// The reason shown for a test describes its last attempt only.
func TestFailureDetailFollowsLastAttempt(t *testing.T) {
	var replies atomic.Value
	var calls atomic.Int32
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, _ *http.Request) {
		list := replies.Load().([]string)
		reply := list[min(int(calls.Add(1)), len(list))-1]
		if reply == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(w, reply)
	})
	ctx := t.Context()
	scope := addScope(t, rt.db)
	rt.options.TestTargets[0].Attempts = 2
	d := testDraft()
	d.Connections[0].Attempts = 2
	d.Profiles[0].BatchSize = 2
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "secret")
	require.NoError(t, err)
	const one, two = `{"data":[{"index":0,"embedding":[0,1]}]}`, `{"data":[{"index":0,"embedding":[0,1]},{"index":1,"embedding":[1,0]}]}`
	for _, c := range []struct {
		replies        []string
		status, detail string
		code, attempts int
	}{
		{[]string{"", ""}, "unavailable", "http_error", http.StatusServiceUnavailable, 2},
		{[]string{"", one, two}, supportedStatus, "", 0, 3},
		{[]string{"", `not json`}, "unsupported", "invalid_response", 0, 2},
		{[]string{"", `{"data":[]}`}, "unsupported", "invalid_response", 0, 2},
	} {
		calls.Store(0)
		replies.Store(c.replies)
		ev, err := rt.Probe(ctx, scope, v, FeatureSearch, "p1", true)
		require.NoError(t, err)
		require.Equal(t, c.status, ev.Status, c.replies)
		require.Equal(t, c.detail, ev.Detail, c.replies)
		require.Equal(t, c.code, ev.HTTPStatus, c.replies)
		require.Equal(t, c.attempts, ev.Attempts, c.replies)
	}
}
