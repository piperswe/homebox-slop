package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"golang.org/x/time/rate"
)

// embeddingsPath is where the fixtures serve embeddings.
const embeddingsPath = "/v1/" + opEmbed

// fakeVector is a stable direction for one input. Different seeds differ.
func fakeVector(seed string, n int) []any {
	sum := sha256.Sum256([]byte(seed))
	out := make([]any, n)
	for i := range out {
		out[i] = float64(sum[i%len(sum)]) - 127.5
	}
	return out
}

// encoder is a multimodal provider fixture. Its faults imitate models that
// ignore part of their input or return an unusable reply.
type encoder struct {
	mu       sync.Mutex
	fault    string
	status   int
	requests []encoderRequest
	calls    atomic.Int32
}

type encoderRequest struct {
	Path, Key, Text, Image string
	Body                   map[string]any
}

func (e *encoder) set(fault string, status int) {
	e.mu.Lock()
	e.fault, e.status = fault, status
	e.mu.Unlock()
}

func (e *encoder) seen() []encoderRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.requests
	e.requests = nil
	return out
}

// inputs finds the text and the picture of one multimodal input.
func inputs(v any) (text, image string) {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "data:image/") {
			return "", x
		}
		return x, ""
	case []any:
		for _, item := range x {
			t, i := inputs(item)
			text, image = text+t, image+i
		}
	case map[string]any:
		for _, key := range []string{"content", "text", "image_url", "url"} {
			if key == "text" && x["type"] != "text" {
				continue
			}
			t, i := inputs(x[key])
			text, image = text+t, image+i
		}
	}
	return text, image
}

func (e *encoder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.calls.Add(1)
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	source := body["input"]
	if body["messages"] != nil {
		source = body["messages"]
	}
	text, image := inputs(source)
	e.mu.Lock()
	fault, status := e.fault, e.status
	e.requests = append(e.requests, encoderRequest{r.URL.Path, r.Header.Get("Authorization"), text, image, body})
	e.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":5007,"message":"private upstream text"}]}`)
		return
	}
	dimensions := 8
	if fault == "dimensions" {
		dimensions = 4
	}
	if fault == "malformed" {
		_, _ = fmt.Fprint(w, `not json`)
		return
	}
	embedding := func(text, image string) []any {
		seed := text + "|" + image
		switch {
		case fault == "constant":
			seed = ""
		case fault == "constant-text" && image == "":
			seed = "text"
		case fault == "ignores-text" && image != "":
			seed = image
		case fault == "ignores-image" && text != "":
			seed = text
		}
		vector := fakeVector(seed, dimensions)
		if fault == "null" {
			vector[1] = nil
		}
		return vector
	}
	type datum struct {
		Index     int   `json:"index"`
		Embedding []any `json:"embedding"`
	}
	data := []datum{{0, embedding(text, image)}}
	if list, ok := body["input"].([]any); ok {
		if _, texts := list[0].(string); texts {
			data = data[:0]
			for i, item := range list {
				data = append(data, datum{i, embedding(item.(string), "")})
			}
		}
	}
	reply := map[string]any{"data": data}
	if model, ok := strings.CutPrefix(r.URL.Path, "/v1/run/"); ok {
		if fault == "model" {
			model = "@cf/other/model"
		}
		reply["model"] = model
		reply = map[string]any{"success": true, "result": reply}
		if fault == "bare" {
			reply = reply["result"].(map[string]any)
		}
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func imageRuntime(t *testing.T, provider string, h http.Handler) (*Runtime, Scope, *Target) {
	t.Helper()
	rt := mockRuntime(t, config.DriverSqlite3, h.ServeHTTP)
	rt.deployment.Driver, rt.deployment.Experimental = embeddingDriver, true
	rt.index = func(context.Context, *sql.Tx, uuid.UUID, Settings) error { return nil }
	rt.attempts = rate.NewLimiter(rate.Inf, 0)
	g := &rt.options.TestTargets[0]
	g.Provider, g.Features, g.Data = provider, []string{FeaturePhotos, FeatureSearch}, []string{FeaturePhotos, fieldQuery, "name"}
	return rt, addScope(t, rt.db), g
}

func imageProfile(model string) Profile {
	return Profile{ID: "p1", Name: "Images", Connection: "one", Model: model, Operation: opImage, Dimensions: 8, CrossModal: true, Joint: true}
}

func TestManagedGemini(t *testing.T) {
	const model = "google/gemini-embedding-2"
	mock := &encoder{}
	rt, scope, g := imageRuntime(t, providerGemini, mock)
	ctx := t.Context()
	d := testDraft()
	d.Profiles[0] = imageProfile(model)
	d.Assignments = map[string]Assignment{FeaturePhotos: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "image-key")
	require.NoError(t, err)
	ev, err := rt.Probe(ctx, scope, v, FeaturePhotos, "p1", true)
	require.NoError(t, err)
	require.Equal(t, supportedStatus, ev.Status)
	require.ElementsMatch(t, []string{opImage, opCrossModal, opJoint}, ev.Signals)
	require.Equal(t, 7, ev.Attempts)
	requests := mock.seen()
	require.Len(t, requests, 7)
	for _, r := range requests {
		require.Equal(t, embeddingsPath, r.Path)
		require.Equal(t, "Bearer image-key", r.Key)
		require.Equal(t, model, r.Body["model"])
		require.Equal(t, map[string]any{"data_collection": "deny", "zdr": true}, r.Body["provider"])
	}
}

// A model must show that every input it claims to read changes the vector.
func TestImageProbeRejectsIgnoredInputs(t *testing.T) {
	for _, provider := range []string{providerRouter, providerWorkers} {
		t.Run(provider, func(t *testing.T) {
			mock := &encoder{}
			rt, scope, g := imageRuntime(t, provider, mock)
			ctx := t.Context()
			d := testDraft()
			// An ID the provider does not document is tested like any other.
			d.Profiles[0] = imageProfile("@cf/vendor/manual-encoder")
			d.Assignments = map[string]Assignment{FeaturePhotos: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
			v, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			v, err = rt.SetCredential(ctx, scope, v, "one", "image-key")
			require.NoError(t, err)
			probe := func(fault string, status int) Evidence {
				mock.set(fault, status)
				ev, err := rt.Probe(ctx, scope, v, FeaturePhotos, "p1", true)
				require.NoError(t, err)
				return ev
			}
			ev := probe("", 0)
			require.Equal(t, supportedStatus, ev.Status)
			require.ElementsMatch(t, []string{opImage, opCrossModal, opJoint}, ev.Signals)
			for _, r := range mock.seen() {
				require.Equal(t, "Bearer image-key", r.Key)
				if provider == providerWorkers {
					require.Equal(t, "/v1/run/@cf/vendor/manual-encoder", r.Path)
				}
			}
			faults := []string{"constant", "constant-text", "ignores-text", "ignores-image", "dimensions", "null", "malformed"}
			if provider == providerWorkers {
				faults = append(faults, "model")
			}
			for _, fault := range faults {
				require.Equal(t, "unsupported", probe(fault, 0).Status, fault)
			}
			// Unusable evidence replaces the earlier success.
			plan, err := rt.Plan(ctx, scope, v, false)
			require.NoError(t, err)
			require.Contains(t, plan.Blocked, FeaturePhotos+"/p1/probe")
			_, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}, Clear: true}, false)
			require.ErrorIs(t, err, ErrPolicy)
			if provider == providerWorkers {
				require.Equal(t, supportedStatus, probe("bare", 0).Status)
			}
			require.Equal(t, supportedStatus, probe("", 0).Status)
			refused := probe("", http.StatusUnauthorized)
			require.Equal(t, "authentication", refused.Status)
			require.Equal(t, http.StatusUnauthorized, refused.HTTPStatus)
			require.Equal(t, "model_not_found", refused.Detail)
			require.Equal(t, "unavailable", probe("", http.StatusBadRequest).Status)
			// A transient outage keeps the last conclusive evidence.
			plan, err = rt.Plan(ctx, scope, v, false)
			require.NoError(t, err)
			require.Contains(t, plan.Blocked, FeaturePhotos+"/p1/probe")
			require.Equal(t, supportedStatus, probe("", 0).Status)

			plan, err = rt.Plan(ctx, scope, v, false)
			require.NoError(t, err)
			require.Empty(t, plan.Blocked)
			v, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}, Clear: true}, false)
			require.NoError(t, err)
			snap, epoch, err := rt.claimBuild(ctx)
			require.NoError(t, err)
			require.NoError(t, rt.activateBuild(ctx, snap, epoch, JobProgress{}))
			active, err := rt.Resolve(ctx, scope)
			require.NoError(t, err)
			binding, err := active.Lookup(ctx, FeaturePhotos, "")
			require.NoError(t, err)
			_, err = binding.Images().EmbedImage(ctx, synthetic())
			require.NoError(t, err)
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			v = st.Version
			require.Equal(t, "unsupported", probe("dimensions", 0).Status)
			mock.set("", 0)
			before := mock.calls.Load()
			_, err = binding.Images().EmbedImage(ctx, synthetic())
			require.ErrorIs(t, err, ErrProbe)
			require.ErrorIs(t, err, embed.ErrImageProvider)
			require.Equal(t, before, mock.calls.Load())
		})
	}
}

func TestDocumentedModelsKeepTheirOperations(t *testing.T) {
	rt, scope, g := imageRuntime(t, providerWorkers, &encoder{})
	ctx := t.Context()
	var version int64
	save := func(p Profile) error {
		d := testDraft()
		d.Profiles[0] = p
		d.Assignments = map[string]Assignment{}
		next, err := rt.SaveDraft(ctx, scope, version, d)
		if err == nil {
			version = next
		}
		return err
	}
	require.ErrorIs(t, save(imageProfile(config.WorkersAIRerankModel)), ErrPolicy)
	require.ErrorIs(t, save(Profile{ID: "p1", Name: "Rank", Connection: "one", Model: config.WorkersAIImageModel, Operation: opRerank, Candidates: 2}), ErrPolicy)
	require.ErrorIs(t, save(Profile{ID: "p1", Name: "Boxes", Connection: "one", Model: config.WorkersAIImageModel, Operation: opRegions, Regions: 2}), ErrPolicy)
	require.NoError(t, save(imageProfile(config.WorkersAIImageModel)))
	g.Provider = providerRouter
	require.NoError(t, save(imageProfile("google/gemini-embedding-2")))
}

// One router connection and one key serve every kind of model the router
// offers. Each profile still has its own test, approval and daily limit.
func TestOneRouterConnection(t *testing.T) {
	const key = "Bearer shared-key"
	routing := map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}
	mock := &encoder{}
	var paths sync.Map
	rt, scope, g := imageRuntime(t, providerRouter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		count, _ := paths.LoadOrStore(r.URL.Path, new(atomic.Int32))
		count.(*atomic.Int32).Add(1)
		switch r.URL.Path {
		case embeddingsPath:
			mock.ServeHTTP(w, r)
		case "/v1/decisions":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || !assert.ObjectsAreEqual(routing, body["provider"]) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprint(w, `{"answers":{"t0":{"type":"noul","noul":0.9},"t1":{"type":"noul","noul":0.1}}}`)
		case "/v1/chat/completions":
			_, _ = fmt.Fprint(w, `{"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"fields\":[{\"kind\":\"total\",\"value\":\"125.00\",\"page\":1,\"uncertain\":false}]}"}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	g.Features = []string{FeatureSearch, FeaturePhotos, FeatureTags, FeatureInvoice}
	g.Data = []string{FeaturePhotos, fieldQuery, "name", "paths", classDocuments}
	ctx := t.Context()
	d := testDraft()
	text := Profile{ID: "p1", Name: "Text", Connection: "one", Model: "openai/text-embedding-3-large", Operation: opEmbed, Dimensions: 8, BatchSize: 8, Daily: 3}
	image := imageProfile("google/gemini-embedding-2")
	image.ID = "p2"
	d.Profiles = []Profile{text, image,
		{ID: "p3", Name: "Tags", Connection: "one", Model: "cloudflare/clef-2", Operation: opDecisions},
		{ID: "p4", Name: "Receipts", Connection: "one", Model: "vendor/reader", Operation: opChat, OutputMode: "json_object", OutputLimit: 2000}}
	d.Assignments = map[string]Assignment{
		FeatureSearch:  {Mode: ModeAssigned, Profile: "p1", Data: []string{fieldQuery, "name"}},
		FeatureTags:    {Mode: ModeAssigned, Profile: "p3", Data: []string{"name", "paths"}},
		FeatureInvoice: {Mode: ModeAssigned, Profile: "p4", Data: []string{classDocuments, FeaturePhotos}},
	}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "shared-key")
	require.NoError(t, err)
	for feature, id := range map[string]string{FeatureSearch: "p1", FeatureTags: "p3", FeatureInvoice: "p4"} {
		ev, err := rt.Probe(ctx, scope, v, feature, id, true)
		require.NoError(t, err)
		require.Equal(t, supportedStatus, ev.Status, feature)
	}
	for _, r := range mock.seen() {
		require.Equal(t, text.Model, r.Body["model"])
		require.Equal(t, routing, r.Body["provider"])
	}
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	var approve []string
	for _, flow := range plan.Flows {
		approve = append(approve, flow.Digest)
	}
	_, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: approve}, false)
	require.NoError(t, err)
	activate := func() Settings {
		snap, epoch, err := rt.claimBuild(ctx)
		require.NoError(t, err)
		require.NoError(t, rt.activateBuild(ctx, snap, epoch, JobProgress{}))
		st, err := rt.Read(ctx, scope.Group)
		require.NoError(t, err)
		v = st.Version
		return st.Draft
	}
	d = activate()
	before, err := rt.EvidenceFor(ctx, scope, d)
	require.NoError(t, err)

	// Photos join the same connection. Nothing else needs a second key.
	d.Assignments[FeaturePhotos] = Assignment{Mode: ModeAssigned, Profile: "p2", Data: []string{FeaturePhotos, fieldQuery, "name"}}
	v, err = rt.SaveDraft(ctx, scope, v, d)
	require.NoError(t, err)
	ev, err := rt.Probe(ctx, scope, v, FeaturePhotos, "p2", true)
	require.NoError(t, err)
	require.Equal(t, supportedStatus, ev.Status)
	require.ElementsMatch(t, []string{opImage, opCrossModal, opJoint}, ev.Signals)
	for _, r := range mock.seen() {
		require.Equal(t, image.Model, r.Body["model"])
		require.Equal(t, map[string]any{"data_collection": "deny", "zdr": true}, r.Body["provider"])
	}
	after, err := rt.EvidenceFor(ctx, scope, d)
	require.NoError(t, err)
	for _, e := range before {
		if e.Status == supportedStatus {
			require.Contains(t, after, e)
		}
	}
	plan, err = rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	var fresh []Flow
	for _, flow := range plan.Flows {
		if flow.Changed {
			fresh = append(fresh, flow)
		}
	}
	require.Len(t, fresh, 1)
	require.Equal(t, FeaturePhotos, fresh[0].Feature)
	_, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Clear: true}, false)
	require.Error(t, err)
	_, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Approve: []string{fresh[0].Digest}, Clear: true}, false)
	require.NoError(t, err)
	activate()
	for _, path := range []string{embeddingsPath, "/v1/decisions", "/v1/chat/completions"} {
		_, ok := paths.Load(path)
		require.True(t, ok, path)
	}
	paths.Range(func(path, _ any) bool {
		require.Contains(t, []string{embeddingsPath, "/v1/decisions", "/v1/chat/completions"}, path)
		return true
	})

	// The text profile runs out of its own daily allowance. Photos do not.
	active, err := rt.Resolve(ctx, scope)
	require.NoError(t, err)
	search, err := active.Lookup(ctx, FeatureSearch, "")
	require.NoError(t, err)
	photos, err := active.Lookup(ctx, FeaturePhotos, "")
	require.NoError(t, err)
	// The test above already used part of today's allowance.
	for range text.Daily + 1 {
		if _, err = search.Text().EmbedQuery(ctx, "white square"); err != nil {
			break
		}
	}
	require.ErrorIs(t, err, ErrQuota)
	_, err = photos.Images().EmbedImage(ctx, synthetic())
	require.NoError(t, err)
}

// A detector is accepted on evidence, whatever its model ID is.
func TestManagedWorkersRegions(t *testing.T) {
	const model = "@cf/vendor/manual-detector"
	var reply atomic.Value
	var status, calls atomic.Int32
	reply.Store(`{"success":true,"result":{"result":{"objects":[{"x_min":0.1,"y_min":0.2,"x_max":0.7,"y_max":0.8}]}}}`)
	rt, scope, g := imageRuntime(t, providerWorkers, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		if r.URL.Path != "/v1/run/"+model || r.Header.Get("Authorization") != "Bearer image-key" || json.NewDecoder(r.Body).Decode(&body) != nil || body["target"] != "white square" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if code := status.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		_, _ = fmt.Fprint(w, reply.Load())
	}))
	g.Features, g.Data = []string{FeaturePhotos, FeatureRegions}, []string{FeaturePhotos, "name"}
	ctx := t.Context()
	d := testDraft()
	d.Profiles[0] = Profile{ID: "p1", Name: "Boxes", Connection: "one", Model: model, Operation: opRegions, Regions: 2}
	d.Assignments = map[string]Assignment{FeatureRegions: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "image-key")
	require.NoError(t, err)
	probe := func() string {
		ev, err := rt.Probe(ctx, scope, v, FeatureRegions, "p1", true)
		require.NoError(t, err)
		return ev.Status
	}
	require.Equal(t, supportedStatus, probe())
	for _, bad := range []string{`not json`, `{"success":true,"result":{"objects":null}}`, `{"success":false,"result":{"objects":[]}}`, `{"success":true,"result":{"objects":[]}}`} {
		reply.Store(bad)
		require.Equal(t, "unsupported", probe(), bad)
	}
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Contains(t, plan.Blocked, FeatureRegions+"/p1/probe")
	reply.Store(`{"objects":[{"x_min":0.1,"y_min":0.2,"x_max":0.7,"y_max":0.8}]}`)
	require.Equal(t, supportedStatus, probe())
	status.Store(http.StatusUnauthorized)
	require.Equal(t, "authentication", probe())
	status.Store(0)
	require.Equal(t, supportedStatus, probe())

	// Only the missing photo index still blocks it. The test no longer does.
	plan, err = rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Equal(t, []string{FeatureRegions + "/crops"}, plan.Blocked)
	require.Positive(t, calls.Load())
}
