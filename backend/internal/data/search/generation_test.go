package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGenerationZeroKeepsVisualSearch(t *testing.T) {
	ctx := t.Context()
	db := openMigratedTestDB(t)
	group, _ := newTestFixture(t, db)
	var cfg config.Config
	cfg.Search.Driver = DriverEmbedding
	cfg.Search.Embedding = config.EmbeddingConf{Experimental: true, ImageSearch: true}
	rt := ai.Open(db.Sql(), &cfg, embed.NewInferenceLimits(4), IndexCapacity(db.Dialect(), 0))
	e := newEmbeddingEngineWithProvider(embed.Unavailable(), cfg.Search.Embedding, db, nil, false, rt)
	defer func() { _ = e.Close() }()
	scope := ai.Scope{Group: group.ID, Actor: uuid.New()}
	require.True(t, e.ForGroup(ctx, group.ID).ImageSearchEnabled())
	v, err := rt.SaveDraft(ctx, scope, 0, ai.Settings{})
	require.NoError(t, err)
	require.Same(t, e, e.ForGroup(ctx, group.ID))
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	_, err = rt.Apply(ctx, scope, ai.Approval{Version: v, Digest: plan.Digest, Clear: true}, false)
	require.NoError(t, err)
	require.False(t, e.ForGroup(ctx, group.ID).ImageSearchEnabled())
}

func TestGenerationSwitch(t *testing.T) {
	ctx := t.Context()
	db := openMigratedTestDSN(t, "file:"+filepath.Join(t.TempDir(), "index.db")+"?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1")
	group, kind := newTestFixture(t, db)
	item, err := db.Entity.Create().SetGroup(group).SetEntityType(kind).SetName("Camera").SetNotes("private notes").Save(ctx)
	require.NoError(t, err)
	var leaked atomic.Bool
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct {
			Input []string
			Model string
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(400)
			return
		}
		rows := []any{}
		for i, input := range in.Input {
			if strings.Contains(input, "private") {
				leaked.Store(true)
			}
			vec := []int{0, 1}
			if in.Model == "first" {
				vec = []int{1, 0}
			}
			rows = append(rows, map[string]any{"index": i, "embedding": vec})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
	defer server.Close()
	scope := ai.Scope{Group: group.ID, Actor: uuid.New()}
	var cfg config.Config
	cfg.Search.Driver = DriverEmbedding
	rt := ai.Open(db.Sql(), &cfg, embed.NewInferenceLimits(4), IndexCapacity(db.Dialect(), 0))
	e := newEmbeddingEngineWithProvider(embed.Unavailable(), cfg.Search.Embedding, db, nil, false, rt)
	defer func() { _ = e.Close() }()
	d := ai.Settings{Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: "openai", Endpoint: server.URL + "/v1", Local: true, Source: "keyless", Enabled: true, Attempts: 1, Concurrency: 1, Timeout: 15}}, Profiles: []ai.Profile{{ID: "p", Connection: "one", Name: "Text", Model: "first", Operation: "embeddings", BatchSize: 8, Dimensions: 2}}, Assignments: map[string]ai.Assignment{ai.FeatureSearch: {Mode: ai.ModeAssigned, Profile: "p", Data: []string{"name", "query"}}}}
	publish := func(rollback bool) {
		st, err := rt.Read(ctx, group.ID)
		require.NoError(t, err)
		v := st.Version
		if !rollback {
			v, err = rt.SaveDraft(ctx, scope, v, d)
			require.NoError(t, err)
			ev, err := rt.Probe(ctx, scope, v, ai.FeatureSearch, "p", true)
			require.NoError(t, err)
			require.Equal(t, "supported", ev.Status)
		}
		plan, err := rt.Plan(ctx, scope, v, rollback)
		require.NoError(t, err)
		require.Empty(t, plan.Blocked)
		require.Equal(t, []string{ai.FeatureSearch}, plan.Rebuild)
		approval := ai.Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}
		if len(plan.Purge) > 0 {
			_, err = rt.Apply(ctx, scope, approval, rollback)
			require.ErrorIs(t, err, ai.ErrPolicy)
			approval.Clear = true
		}
		_, err = rt.Apply(ctx, scope, approval, rollback)
		require.NoError(t, err)
	}
	run := func() {
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		go func() { defer close(done); rt.RunBuilds(work, e.buildGeneration) }()
		require.Eventually(t, func() bool { job, err := rt.Job(ctx, group.ID); return err == nil && job.Status == "complete" }, 12*time.Second, 50*time.Millisecond)
		cancel()
		<-done
	}
	publish(false)
	run()
	prior := e.ForGroup(ctx, group.ID)
	require.Equal(t, "first", prior.provider.Model())
	require.Same(t, e.collections, prior.collections)
	priorCollection, err := prior.loadCollection(ctx, group.ID)
	require.NoError(t, err)
	prior.visualQueries.cache = newQueryLRUCache(embeddingQueryCache)
	prior.visualQueries.cache.put("prior model", []float32{1, 0})
	_, err = prior.embedQueryCached(ctx, "camera")
	require.NoError(t, err)
	afterFirst := calls.Load()
	again := e.ForGroup(ctx, group.ID)
	require.Same(t, prior, again)
	_, err = again.embedQueryCached(ctx, "camera")
	require.NoError(t, err)
	require.Equal(t, afterFirst, calls.Load())
	require.NotSame(t, prior, e.ForGroup(WithPrincipal(ctx, scope.Actor), group.ID))
	cached, err := prior.loadGroupCache(ctx, group.ID)
	require.NoError(t, err)
	require.Len(t, cached.vectors, 1)
	_, err = db.Sql().ExecContext(ctx, "DELETE FROM ai_text_vectors WHERE group_id=$1", group.ID)
	require.NoError(t, err)
	cached, err = prior.loadGroupCache(ctx, group.ID)
	require.NoError(t, err)
	require.Empty(t, cached.vectors)
	require.False(t, leaked.Load())
	d.Profiles[0].Model = "second"
	publish(false)
	require.Equal(t, "first", e.ForGroup(ctx, group.ID).provider.Model())
	_, err = item.Update().SetName("Camera updated").Save(ctx)
	require.NoError(t, err)
	run()
	current := e.ForGroup(ctx, group.ID)
	require.Equal(t, "second", current.provider.Model())
	require.Same(t, e.collections, current.collections)
	require.Nil(t, current.visualQueries.cache, "a new profile cannot inherit old query vectors")
	currentCollection, err := current.loadCollection(ctx, group.ID)
	require.NoError(t, err)
	require.NotSame(t, priorCollection, currentCollection, "item mutation invalidates the shared snapshot")
	require.Equal(t, "Camera updated", currentCollection.rows[0].Name)
	require.NotContains(t, projectedDocs(current.managed.text, currentCollection.rows)[item.ID].rich(), "private notes")
	require.NotEqual(t, prior.generation(), current.generation())
	count := calls.Load()
	_, err = prior.provider.EmbedQuery(ctx, "old")
	require.Error(t, err)
	require.Equal(t, count, calls.Load())
	report, err := e.Progress(ctx, group.ID)
	require.NoError(t, err)
	require.True(t, report.Text.Ready)
	publish(true)
	require.NoError(t, db.Entity.DeleteOne(item).Exec(ctx))
	run()
	require.Equal(t, "first", e.ForGroup(ctx, group.ID).provider.Model())
	var n int
	require.NoError(t, db.Sql().QueryRow("SELECT COUNT(*) FROM ai_text_vectors").Scan(&n))
	require.Zero(t, n)
}

func TestGenerationZeroMigration(t *testing.T) {
	ctx := t.Context()
	db := openMigratedTestDSN(t, "file:"+filepath.Join(t.TempDir(), "zero.db")+"?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1")
	group, kind := newTestFixture(t, db)
	item, err := db.Entity.Create().SetGroup(group).SetEntityType(kind).SetName("Camera").Save(ctx)
	require.NoError(t, err)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct{ Input []string }
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(400)
			return
		}
		rows := []any{}
		for i := range in.Input {
			rows = append(rows, map[string]any{"index": i, "embedding": []int{1, 0}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
	defer server.Close()
	scope := ai.Scope{Group: group.ID, Actor: uuid.New()}
	var cfg config.Config
	cfg.Search.Driver = DriverEmbedding
	cfg.Search.Embedding = config.EmbeddingConf{Provider: "openai", Model: "local-model", BaseURL: server.URL + "/v1", Dimensions: 2}
	rt := ai.Open(db.Sql(), &cfg, embed.NewInferenceLimits(4), IndexCapacity(db.Dialect(), 0))
	provider, err := embed.NewProvider(cfg.Search.Embedding)
	require.NoError(t, err)
	e := newEmbeddingEngineWithProvider(provider, cfg.Search.Embedding, db, nil, false, rt)
	defer func() { _ = e.Close() }()
	require.NoError(t, e.upsertEmbedding(ctx, item.ID, group.ID, hashEmbeddingText("Name: Camera"), []float32{1, 0}))
	d, blocked := rt.Migration(scope)
	require.Empty(t, blocked)
	require.Len(t, d.Profiles, 1)
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	require.Zero(t, calls.Load())
	ev, err := rt.Probe(ctx, scope, v, ai.FeatureSearch, d.Profiles[0].ID, true)
	require.NoError(t, err)
	require.Equal(t, "supported", ev.Status)
	initial := calls.Load()
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	_, err = rt.Apply(ctx, scope, ai.Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}, Clear: true}, false)
	require.NoError(t, err)
	var copied int
	require.NoError(t, db.Sql().QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_text_vectors WHERE group_id=$1", group.ID).Scan(&copied))
	require.Equal(t, 1, copied)
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); rt.RunBuilds(work, e.buildGeneration) }()
	require.Eventually(t, func() bool { job, err := rt.Job(ctx, group.ID); return err == nil && job.Status == "complete" }, 10*time.Second, 50*time.Millisecond)
	cancel()
	<-done
	require.Equal(t, initial, calls.Load())
}
