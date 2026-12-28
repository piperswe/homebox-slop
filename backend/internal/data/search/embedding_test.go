package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

const fakeEmbedModel = "fake-v1"

type fakeEmbedProvider struct {
	mu           sync.Mutex
	name         string
	model        string
	dims         int
	maxBatch     int
	minScore     float64
	docCalls     int
	queryCalls   int
	docTexts     []string
	failQueryErr error
	vecFor       func(text string) []float32
}

func (f *fakeEmbedProvider) Name() string             { return f.name }
func (f *fakeEmbedProvider) Model() string            { return f.model }
func (f *fakeEmbedProvider) Dimensions() int          { return f.dims }
func (f *fakeEmbedProvider) MaxBatchSize() int        { return f.maxBatch }
func (f *fakeEmbedProvider) DefaultMinScore() float64 { return f.minScore }
func (f *fakeEmbedProvider) SupportsMRL() bool        { return false }

func (f *fakeEmbedProvider) EmbedQuery(_ context.Context, query string) ([]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queryCalls++
	if f.failQueryErr != nil {
		return nil, f.failQueryErr
	}
	return f.vecFor(query), nil
}

func (f *fakeEmbedProvider) EmbedDocuments(_ context.Context, texts []string) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.docCalls++
	f.docTexts = append(f.docTexts, texts...)
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = f.vecFor(t)
	}
	return out, nil
}

func openMigratedTestDB(t *testing.T) *ent.Client {
	t.Helper()
	return openMigratedTestDSN(t, "file:"+t.Name()+"?mode=memory&cache=shared&_fk=1")
}

func openMigratedTestDSN(t *testing.T, dsn string) *ent.Client {
	t.Helper()
	db, err := sql.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	fs, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(config.DriverSqlite3))
	require.NoError(t, goose.Up(db, config.DriverSqlite3))

	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
}

func newTestFixture(t *testing.T, db *ent.Client) (*ent.Group, *ent.EntityType) {
	t.Helper()
	ctx := context.Background()
	grp, err := db.Group.Create().SetName("Test Home").Save(ctx)
	require.NoError(t, err)
	et, err := db.EntityType.Create().SetName("Item").SetIsLocation(false).SetGroup(grp).Save(ctx)
	require.NoError(t, err)
	return grp, et
}

type indexTestProvider struct {
	*fakeEmbedProvider
	embedDocuments func(context.Context, []string) ([][]float32, error)
}

func (p indexTestProvider) EmbedDocuments(ctx context.Context, docs []string) ([][]float32, error) {
	return p.embedDocuments(ctx, docs)
}

func TestEmbeddingEngineParallelIndexKeepsSuccessfulBatches(t *testing.T) {
	db := openMigratedTestDSN(t, "file:"+filepath.Join(t.TempDir(), "index.db")+"?_pragma=busy_timeout=999&_pragma=journal_mode=WAL&_fk=1")
	group, kind := newTestFixture(t, db)
	alphaID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	betaID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	failedID := uuid.MustParse("00000000-0000-4000-8000-000000000003")
	for id, name := range map[uuid.UUID]string{alphaID: "Alpha fixture", betaID: "Beta fixture", failedID: "Failed fixture"} {
		_, err := db.Entity.Create().SetID(id).SetName(name).SetGroup(group).SetEntityType(kind).Save(t.Context())
		require.NoError(t, err)
	}
	allowAlpha := make(chan struct{})
	started := make(chan string, 4)
	batchErr := errors.New("failed test batch")
	provider := indexTestProvider{
		fakeEmbedProvider: &fakeEmbedProvider{name: "fixture", model: fakeEmbedModel, dims: 2, maxBatch: 1},
		embedDocuments: func(ctx context.Context, docs []string) ([][]float32, error) {
			switch {
			case strings.Contains(docs[0], "Alpha fixture"):
				started <- "alpha"
				select {
				case <-allowAlpha:
					return [][]float32{{1, 0}}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			case strings.Contains(docs[0], "Beta fixture"):
				started <- "beta"
				return [][]float32{{0, 1}}, nil
			default:
				started <- "failed"
				return nil, batchErr
			}
		},
	}
	engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{IndexConcurrency: 2}, db, nil, false)
	t.Cleanup(func() { _ = engine.Close() })
	// Give the indexing workers the full deadline after the database and fixtures are ready.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- engine.ReindexGroup(ctx, group.ID) }()
	defer func() { close(allowAlpha) }()
	seen := make(map[string]bool)
	for len(seen) < 3 {
		select {
		case name := <-started:
			seen[name] = true
		case <-ctx.Done():
			t.Fatal("other batches did not run while the first batch was blocked")
		}
	}
	// Reaching the third batch means the second worker submitted its result
	// before the first request completed.
	select {
	case err := <-result:
		t.Fatalf("reindex returned before its first batch finished: %v", err)
	default:
	}
	allowAlpha <- struct{}{}
	require.ErrorIs(t, <-result, batchErr)
	cache, err := engine.loadGroupCache(t.Context(), group.ID)
	require.NoError(t, err)
	require.False(t, cache.ready)
	require.Equal(t, []float32{1, 0}, cache.byID[alphaID])
	require.Equal(t, []float32{0, 1}, cache.byID[betaID])
	require.NotContains(t, cache.byID, failedID)
}

func TestEmbeddingEngineSlowBatchKeepsLaterBatchesAndGroupsMoving(t *testing.T) {
	db := openMigratedTestDB(t)
	groups := [2]*ent.Group{}
	healthyGroupItems := [2]uuid.UUID{}
	slowItem := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	for i, id := range []string{"10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002"} {
		group, err := db.Group.Create().SetID(uuid.MustParse(id)).SetName("Home").Save(t.Context())
		require.NoError(t, err)
		groups[i] = group
		kind, err := db.EntityType.Create().SetGroup(group).SetName("Item").Save(t.Context())
		require.NoError(t, err)
		if i == 0 {
			_, err = db.Entity.Create().SetID(slowItem).SetName("Slow fixture").SetGroup(group).SetEntityType(kind).Save(t.Context())
			require.NoError(t, err)
		}
		item, err := db.Entity.Create().SetID(uuid.MustParse(id)).SetName("Healthy fixture").SetGroup(group).SetEntityType(kind).Save(t.Context())
		require.NoError(t, err)
		healthyGroupItems[i] = item.ID
	}
	var slowCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Input []string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Input) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(request.Input[0], "Slow fixture") {
			slowCalls.Add(1)
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,0]}]}`))
	}))
	defer server.Close()
	cfg := config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: server.URL, Model: "test", Dimensions: 2, BatchSize: 1, IndexConcurrency: 1, IndexTimeout: 250 * time.Millisecond}
	provider, err := embed.NewProvider(cfg)
	require.NoError(t, err)
	engine := newEmbeddingEngineWithProvider(provider, cfg, db, nil, false)
	defer func() { _ = engine.Close() }()

	// Start the indexing deadline after migrations and fixture writes.
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	err = engine.ReindexAll(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.False(t, embed.IsRateLimited(err))
	require.True(t, embed.RetryAt(err).IsZero())
	require.EqualValues(t, 1, slowCalls.Load(), "a provider timeout is not retried inline")
	for i, group := range groups {
		cache, err := engine.loadGroupCache(ctx, group.ID)
		require.NoError(t, err)
		require.Contains(t, cache.byID, healthyGroupItems[i])
		require.Equal(t, i == 1, cache.ready, "the group containing the failed batch remains pending")
	}
}

func TestEmbeddingEngine_ReindexHashCacheAndCascade(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	grp, et := newTestFixture(t, db)

	e1, err := db.Entity.Create().SetName("Cordless Drill").SetDescription("18V power tool").SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	e2, err := db.Entity.Create().SetName("Oak Table").SetDescription("Dining room furniture").SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{
		name:     "fake",
		model:    fakeEmbedModel,
		dims:     2,
		maxBatch: 32,
		minScore: 0.5,
		vecFor: func(text string) []float32 {
			if strings.Contains(strings.ToLower(text), "drill") || strings.Contains(strings.ToLower(text), "tool") {
				return []float32{1, 0}
			}
			return []float32{0, 1}
		},
	}
	eng := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{
		Hybrid:          true,
		MinScore:        -1,
		MaxHits:         100,
		QueryTimeout:    time.Second,
		IndexTimeout:    5 * time.Second,
		CircuitCooldown: 30 * time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = eng.Close() })

	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))
	assert.Equal(t, 1, prov.docCalls)
	assert.Len(t, prov.docTexts, 2)

	// Second reindex with no changes skips all entities (content_hash hit).
	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))
	assert.Equal(t, 1, prov.docCalls)

	// Updating one entity only re-embeds that entity.
	_, err = db.Entity.UpdateOneID(e1.ID).SetDescription("20V brushless power tool").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))
	assert.Equal(t, 2, prov.docCalls)
	assert.Len(t, prov.docTexts, 3)

	// Deleting e2 cascades its embedding row automatically.
	require.NoError(t, db.Entity.DeleteOneID(e2.ID).Exec(ctx))
	var cnt int
	require.NoError(t, db.Sql().QueryRowContext(ctx, "SELECT COUNT(*) FROM entity_embeddings").Scan(&cnt))
	assert.Equal(t, 1, cnt)
}

func TestEmbeddingEngine_TieredHybridRankingAndQueryCache(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	grp, et := newTestFixture(t, db)
	otherGrp, otherET := newTestFixture(t, db)

	exactItem, err := db.Entity.Create().
		SetName("Power Tool").
		SetDescription("Exact name match").
		SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	semanticHigh, err := db.Entity.Create().
		SetName("Cordless Drill").
		SetDescription("High similarity").
		SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	semanticLow, err := db.Entity.Create().
		SetName("Hammer").
		SetDescription("Moderate similarity").
		SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	_, err = db.Entity.Create().
		SetName("Cordless Drill Other Home").
		SetGroup(otherGrp).SetEntityType(otherET).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{
		name:     "fake",
		model:    fakeEmbedModel,
		dims:     2,
		maxBatch: 32,
		minScore: 0.5,
		vecFor: func(text string) []float32 {
			low := strings.ToLower(text)
			switch {
			case strings.Contains(low, "cordless drill"):
				return []float32{0.99, 0.14}
			case strings.Contains(low, "hammer"):
				return []float32{0.8, 0.6}
			case strings.Contains(low, "exact name match"):
				return []float32{0.1, 0.99} // low vector score, but exact name match!
			default:
				return []float32{1, 0}
			}
		},
	}
	eng := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{
		Hybrid:          true,
		MinScore:        -1,
		MaxHits:         100,
		QueryTimeout:    time.Second,
		IndexTimeout:    5 * time.Second,
		CircuitCooldown: 30 * time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = eng.Close() })

	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))
	require.NoError(t, eng.ReindexGroup(ctx, otherGrp.ID))

	pred, ranked, err := eng.Rank(ctx, grp.ID, "power tool")
	require.NoError(t, err)
	require.NotNil(t, pred)
	require.Len(t, ranked, 3)
	// Option A: exact match pinned first, then vector hits descending by cosine.
	assert.Equal(t, exactItem.ID, ranked[0])
	assert.Equal(t, semanticHigh.ID, ranked[1])
	assert.Equal(t, semanticLow.ID, ranked[2])

	// Repeated query hits the LRU cache instead of calling the provider again.
	assert.Equal(t, 1, prov.queryCalls)
	_, _, err = eng.Rank(ctx, grp.ID, "power tool")
	require.NoError(t, err)
	assert.Equal(t, 1, prov.queryCalls)

	// Group isolation check: other home's item must never appear in ranked IDs or results.
	got, err := db.Entity.Query().Where(entity.HasGroupWith(group.ID(otherGrp.ID)), pred).All(ctx)
	require.NoError(t, err)
	assert.Empty(t, got)
	for _, id := range ranked {
		row, rErr := db.Entity.Query().Where(entity.ID(id)).WithGroup().Only(ctx)
		require.NoError(t, rErr)
		assert.Equal(t, grp.ID, row.Edges.Group.ID)
	}
	_ = uuid.Nil

	// Quote-only query returns nil predicate.
	nilPred, nilRanked, err := eng.Rank(ctx, grp.ID, `""`)
	require.NoError(t, err)
	assert.Nil(t, nilPred)
	assert.Nil(t, nilRanked)
}

func TestEmbeddingHybridPredicateIncludesQuotedExactMatch(t *testing.T) {
	ctx := t.Context()
	db := openMigratedTestDB(t)
	grp, typ := newTestFixture(t, db)
	exact, err := db.Entity.Create().SetName("Power Tool").SetGroup(grp).SetEntityType(typ).Save(ctx)
	require.NoError(t, err)
	otherExact, err := db.Entity.Create().SetName("POWER TOOL").SetGroup(grp).SetEntityType(typ).Save(ctx)
	require.NoError(t, err)
	keyword, err := db.Entity.Create().SetName("Keyword match").SetDescription("Bench power tool accessories").SetGroup(grp).SetEntityType(typ).Save(ctx)
	require.NoError(t, err)
	vector, err := db.Entity.Create().SetName("Semantic match").SetGroup(grp).SetEntityType(typ).Save(ctx)
	require.NoError(t, err)
	provider := &fakeEmbedProvider{
		name: "fake", model: fakeEmbedModel, dims: 2, maxBatch: 32,
		vecFor: func(value string) []float32 {
			if strings.HasPrefix(strings.ToLower(value), "name: power tool") || strings.HasPrefix(value, "Name: Keyword match") {
				return []float32{0, 1}
			}
			return []float32{1, 0}
		},
	}
	engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{
		Hybrid: true, MinScore: .5, MaxHits: 1, QueryTimeout: time.Second, IndexTimeout: time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = engine.Close() })
	require.NoError(t, engine.ReindexGroup(ctx, grp.ID))

	predicate, ranked, err := engine.Rank(ctx, grp.ID, `" pówer tool "`)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{otherExact.ID}, ranked)
	visible, err := db.Entity.Query().Where(entity.HasGroupWith(group.ID(grp.ID)), predicate).IDs(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{exact.ID, otherExact.ID, keyword.ID, vector.ID}, visible)
}

func TestEmbeddingLocationPathFollowsOverrideFromParentlessItem(t *testing.T) {
	house := &ent.Entity{ID: uuid.New(), Name: "House", Edges: ent.EntityEdges{EntityType: &ent.EntityType{IsLocation: true}}}
	cabinet := &ent.Entity{ID: uuid.New(), Name: "Cabinet", Edges: ent.EntityEdges{EntityType: house.Edges.EntityType, Parent: house}}
	box := &ent.Entity{ID: uuid.New(), Edges: ent.EntityEdges{Location: cabinet}}
	child := &ent.Entity{ID: uuid.New(), Edges: ent.EntityEdges{Parent: box}}
	byID := map[uuid.UUID]*ent.Entity{house.ID: house, cabinet.ID: cabinet, box.ID: box}
	require.Equal(t, "Cabinet", buildLocationPath(child, byID, true, nil))
	require.Equal(t, "House > Cabinet", buildLocationPath(child, byID, false, nil))
}

func TestEmbeddingEngine_CircuitBreakerFallback(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	grp, et := newTestFixture(t, db)

	drill, err := db.Entity.Create().SetName("Cordless Drill").SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{
		name:     "fake",
		model:    fakeEmbedModel,
		dims:     2,
		maxBatch: 32,
		minScore: 0.5,
		vecFor:   func(string) []float32 { return []float32{1, 0} },
	}
	eng := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{
		Hybrid:          true,
		MinScore:        -1,
		MaxHits:         100,
		QueryTimeout:    time.Second,
		IndexTimeout:    5 * time.Second,
		CircuitCooldown: 30 * time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = eng.Close() })

	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))

	// First failure trips circuit breaker and falls back to DatabaseEngine.
	prov.failQueryErr = errors.New("provider down")
	pred, ranked, err := eng.Rank(ctx, grp.ID, "drill")
	require.NoError(t, err)
	assert.Nil(t, ranked)
	require.NotNil(t, pred)
	assert.Equal(t, 1, prov.queryCalls)

	rows, err := db.Entity.Query().Where(pred).All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, drill.ID, rows[0].ID)

	// Next query skips the provider while circuit is open.
	_, _, err = eng.Rank(ctx, grp.ID, "drill")
	require.NoError(t, err)
	assert.Equal(t, 1, prov.queryCalls)
}

func TestEmbeddingEngine_ConcurrentRankAndReindex(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	grp, et := newTestFixture(t, db)

	_, err := db.Entity.Create().SetName("Cordless Drill").SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{
		name:     "fake",
		model:    fakeEmbedModel,
		dims:     2,
		maxBatch: 32,
		minScore: 0.5,
		vecFor:   func(string) []float32 { return []float32{1, 0} },
	}
	eng := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{
		Hybrid:          true,
		MinScore:        -1,
		MaxHits:         100,
		QueryTimeout:    time.Second,
		IndexTimeout:    5 * time.Second,
		CircuitCooldown: 30 * time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = eng.Close() })

	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _, _ = eng.Rank(ctx, grp.ID, "drill")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 10; j++ {
			eng.invalidateAndMarkReady(grp.ID)
			_ = eng.ReindexGroup(ctx, grp.ID)
		}
	}()
	wg.Wait()
}

func TestEmbeddingEngine_IncludesFullLocationPath(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	grp, et := newTestFixture(t, db)
	locType, err := db.EntityType.Create().SetName("Location").SetIsLocation(true).SetGroup(grp).Save(ctx)
	require.NoError(t, err)

	house, err := db.Entity.Create().SetName("House").SetGroup(grp).SetEntityType(locType).Save(ctx)
	require.NoError(t, err)
	garage, err := db.Entity.Create().SetName("Garage").SetParent(house).SetGroup(grp).SetEntityType(locType).Save(ctx)
	require.NoError(t, err)
	bench, err := db.Entity.Create().SetName("Workbench").SetParent(garage).SetGroup(grp).SetEntityType(locType).Save(ctx)
	require.NoError(t, err)
	closet, err := db.Entity.Create().SetName("Closet").SetParent(house).SetGroup(grp).SetEntityType(locType).Save(ctx)
	require.NoError(t, err)

	drill, err := db.Entity.Create().SetName("Cordless Drill").SetParent(bench).SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	// Item inside a non-location container whose Location edge overrides its parent.
	box, err := db.Entity.Create().SetName("Red Toolbox").SetParent(closet).SetLocation(bench).SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	wrench, err := db.Entity.Create().SetName("10mm Wrench").SetParent(box).SetGroup(grp).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{
		name:     "fake",
		model:    fakeEmbedModel,
		dims:     2,
		maxBatch: 32,
		minScore: 0.5,
		vecFor:   func(string) []float32 { return []float32{1, 0} },
	}
	eng := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{
		Hybrid:          true,
		MinScore:        -1,
		MaxHits:         100,
		QueryTimeout:    time.Second,
		IndexTimeout:    5 * time.Second,
		CircuitCooldown: 30 * time.Second,
	}, db, nil, false)
	t.Cleanup(func() { _ = eng.Close() })

	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))

	docByName := map[string]string{}
	for _, doc := range prov.docTexts {
		first, _, _ := strings.Cut(doc, "\n")
		docByName[first] = doc
	}
	assert.Contains(t, docByName["Name: "+drill.Name], "Location: House > Garage > Workbench")
	assert.Contains(t, docByName["Name: "+wrench.Name], "Location: House > Garage > Workbench")

	// Renaming a parent location invalidates content_hash and re-embeds descendants.
	prov.docTexts = nil
	_, err = db.Entity.UpdateOneID(garage.ID).SetName("Workshop").Save(ctx)
	require.NoError(t, err)
	require.NoError(t, eng.ReindexGroup(ctx, grp.ID))

	reembedded := map[string]string{}
	for _, doc := range prov.docTexts {
		first, _, _ := strings.Cut(doc, "\n")
		reembedded[first] = doc
	}
	assert.Contains(t, reembedded["Name: "+drill.Name], "Location: House > Workshop > Workbench")
	assert.Contains(t, reembedded["Name: "+wrench.Name], "Location: House > Workshop > Workbench")
}
