package search

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type performanceTextProvider struct {
	*fakeEmbedProvider
	query func(context.Context, string) ([]float32, error)
}

func (p performanceTextProvider) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return p.query(ctx, text)
}

type performanceImageProvider struct {
	text func(context.Context, string) ([]float32, error)
}

func (p performanceImageProvider) EmbedText(ctx context.Context, text string) ([]float32, error) {
	return p.text(ctx, text)
}

func (performanceImageProvider) EmbedImage(context.Context, []byte) ([]float32, error) {
	return []float32{1, 0}, nil
}

func performanceEngine(t *testing.T) (*EmbeddingEngine, *ent.Group, *ent.EntityType) {
	t.Helper()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	p := &fakeEmbedProvider{name: "test", model: "performance", dims: 2, maxBatch: 4, minScore: .2,
		vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(p, config.EmbeddingConf{Experimental: true, SemanticWeight: 2, MinScore: -1, MaxHits: 100, ImageSearch: true, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1}, db, nil, false)
	e.imageProvider = performanceImageProvider{text: func(context.Context, string) ([]float32, error) { return []float32{1, 0}, nil }}
	t.Cleanup(func() { _ = e.Close() })
	return e, g, et
}

func TestExperimentalRetrievalOverlapsAndKeepsPartialPhotoResults(t *testing.T) {
	e, g, et := performanceEngine(t)
	a := e.db.Entity.Create().SetName("Silver Camera").SetDescription("A wide lens").SetGroup(g).SetEntityType(et).SaveX(t.Context())
	b := e.db.Entity.Create().SetName("Blue case").SetGroup(g).SetEntityType(et).SaveX(t.Context())
	base := e.provider.(*fakeEmbedProvider)
	base.vecFor = func(s string) []float32 {
		if strings.Contains(s, b.Name) {
			return []float32{0, 1}
		}
		return []float32{1, 0}
	}
	require.NoError(t, e.ReindexGroup(t.Context(), g.ID))
	textStarted, photoStarted := make(chan struct{}), make(chan struct{})
	e.provider = performanceTextProvider{base, func(ctx context.Context, _ string) ([]float32, error) {
		close(textStarted)
		select {
		case <-photoStarted:
			return []float32{1, 0}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, ids, err := e.RankEligibleWithImages(ctx, g.ID, "optics", nil, func(ctx context.Context, _ string, _ map[uuid.UUID]string) (PhotoRankings, error) {
		close(photoStarted)
		select {
		case <-textStarted:
			return PhotoRankings{Joint: []uuid.UUID{b.ID}, JointScores: map[uuid.UUID]float64{b.ID: .9}}, errors.New("partial callback failure")
		case <-ctx.Done():
			return PhotoRankings{}, ctx.Err()
		}
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.ID, b.ID}, ids)
}

func TestExperimentalParallelRetrievalCancelsAndJoinsText(t *testing.T) {
	e, g, et := performanceEngine(t)
	e.db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(et).SaveX(t.Context())
	require.NoError(t, e.ReindexGroup(t.Context(), g.ID))
	started, stopped := make(chan struct{}), make(chan struct{})
	e.provider = performanceTextProvider{e.provider.(*fakeEmbedProvider), func(ctx context.Context, _ string) ([]float32, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, _, err := e.RankEligibleWithImages(ctx, g.ID, "optics", nil, func(ctx context.Context, _ string, _ map[uuid.UUID]string) (PhotoRankings, error) {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
		return PhotoRankings{}, ctx.Err()
	})
	require.ErrorIs(t, err, context.Canceled)
	select {
	case <-stopped:
	default:
		t.Fatal("search returned before joining its text worker")
	}
}

func TestVisualQueryCacheScopeAndEviction(t *testing.T) {
	e, g, _ := performanceEngine(t)
	var calls atomic.Int32
	e.imageProvider = performanceImageProvider{text: func(context.Context, string) ([]float32, error) {
		calls.Add(1)
		return []float32{1, 0}, nil
	}}
	ctx := t.Context()
	vector, err := e.ImageTextQueryVector(ctx, g.ID, "Camera")
	require.NoError(t, err)
	vector[0] = 99
	vector, err = e.ImageTextQueryVector(ctx, g.ID, "Camera")
	require.NoError(t, err)
	require.Equal(t, []float32{1, 0}, vector, "caller cannot mutate the cached value")
	require.EqualValues(t, 1, calls.Load())
	_, err = e.ImageTextQueryVector(ctx, uuid.New(), "Camera")
	require.NoError(t, err)
	_, err = e.ImageTextQueryVector(ctx, g.ID, "camera")
	require.NoError(t, err)
	e.groundedFingerprint = "new model/configuration"
	_, err = e.ImageTextQueryVector(ctx, g.ID, "Camera")
	require.NoError(t, err)
	require.EqualValues(t, 4, calls.Load())
	for i := range embeddingQueryCache {
		_, err = e.ImageTextQueryVector(ctx, g.ID, fmt.Sprint("query ", i))
		require.NoError(t, err)
	}
	_, err = e.ImageTextQueryVector(ctx, g.ID, "Camera")
	require.NoError(t, err)
	require.EqualValues(t, 5+embeddingQueryCache, calls.Load(), "oldest query is evicted")
}

func TestVisualQueryCacheCoalescesAndSeparatesWaiterCancellation(t *testing.T) {
	e, g, _ := performanceEngine(t)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	e.imageProvider = performanceImageProvider{text: func(ctx context.Context, _ string) ([]float32, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return []float32{1, 0}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	first, cancel := context.WithCancel(t.Context())
	defer cancel()
	firstDone := make(chan error, 1)
	go func() { _, err := e.ImageTextQueryVector(first, g.ID, "optics"); firstDone <- err }()
	<-started
	secondDone := make(chan error, 1)
	go func() { _, err := e.ImageTextQueryVector(t.Context(), g.ID, "optics"); secondDone <- err }()
	require.Eventually(t, func() bool {
		e.visualQueries.mu.Lock()
		defer e.visualQueries.mu.Unlock()
		for _, f := range e.visualQueries.flights {
			return f.waiters == 2
		}
		return false
	}, time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-firstDone, context.Canceled)
	close(release)
	require.NoError(t, <-secondDone)
	_, err := e.ImageTextQueryVector(t.Context(), g.ID, "optics")
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
}

func TestVisualQueryCacheDoesNotCacheErrorsOrInvalidVectors(t *testing.T) {
	for _, tc := range []struct {
		name string
		vec  []float32
		err  error
	}{
		{"provider error", []float32{1, 0}, errors.New("offline")},
		{"empty", nil, nil},
		{"nonfinite", []float32{float32(math.Inf(1))}, nil},
		{"oversized", make([]float32, maxGroundedVectorBytes/4+1), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, _ := performanceEngine(t)
			var calls atomic.Int32
			e.imageProvider = performanceImageProvider{text: func(context.Context, string) ([]float32, error) { calls.Add(1); return tc.vec, tc.err }}
			for range 2 {
				vec, err := e.ImageTextQueryVector(t.Context(), g.ID, "optics")
				require.Error(t, err)
				require.Nil(t, vec)
			}
			require.EqualValues(t, 2, calls.Load())
		})
	}
}

func TestVisualQueryCacheCancelsWhenLastWaiterLeaves(t *testing.T) {
	e, g, _ := performanceEngine(t)
	started, stopped := make(chan struct{}), make(chan struct{})
	e.imageProvider = performanceImageProvider{text: func(ctx context.Context, _ string) ([]float32, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := e.ImageTextQueryVector(ctx, g.ID, "optics"); done <- err }()
	<-started
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("inference continued after every waiter canceled")
	}
	e.visualQueries.mu.Lock()
	defer e.visualQueries.mu.Unlock()
	require.Empty(t, e.visualQueries.flights)
	require.Empty(t, e.visualQueries.cache.items)
}

func TestCollectionSnapshotRetriesMixedRevisionLoad(t *testing.T) {
	e, g, et := performanceEngine(t)
	item := e.db.Entity.Create().SetName("Old name").SetGroup(g).SetEntityType(et).SaveX(t.Context())
	var changed atomic.Bool
	e.db.Entity.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			if err == nil && changed.CompareAndSwap(false, true) {
				_, err = e.db.Sql().ExecContext(ctx, "UPDATE entities SET name='New name' WHERE id=$1", item.ID)
			}
			return v, err
		})
	}))
	snapshot, err := e.loadCollection(t.Context(), g.ID)
	require.NoError(t, err)
	require.Equal(t, "New name", snapshot.rows[0].Name)
	require.Contains(t, snapshot.docs[item.ID].rich(), "New name")
	warm, err := e.loadCollection(t.Context(), g.ID)
	require.NoError(t, err)
	require.Same(t, snapshot, warm)
}

func TestCollectionSnapshotReusesUnchangedAndInvalidatesMutations(t *testing.T) {
	e, g, et := performanceEngine(t)
	ctx := t.Context()
	item := e.db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(et).SaveX(ctx)
	other, _ := newTestFixture(t, e.db)
	load := func(gid uuid.UUID) *collectionSnapshot {
		t.Helper()
		s, err := e.loadCollection(ctx, gid)
		require.NoError(t, err)
		return s
	}
	snapshot := load(g.ID)
	require.Same(t, snapshot, load(g.ID))
	otherSnapshot := load(other.ID)
	mutate := func(fn func()) *collectionSnapshot {
		t.Helper()
		before := load(g.ID)
		fn()
		after := load(g.ID)
		require.NotSame(t, before, after)
		require.Greater(t, after.revision, before.revision)
		require.Same(t, otherSnapshot, load(other.ID), "other collection remains cached")
		return after
	}
	tag := e.db.Tag.Create().SetName("Photography").SetGroup(g).SaveX(ctx)
	mutate(func() { e.db.Entity.UpdateOne(item).AddTag(tag).SaveX(ctx) })
	updated := mutate(func() {
		_, err := e.db.Sql().ExecContext(ctx, "UPDATE tags SET name=$1 WHERE id=$2", "Imaging", tag.ID)
		require.NoError(t, err)
	})
	require.Contains(t, updated.docs[item.ID].rich(), "Imaging")
	require.NotContains(t, snapshot.docs[item.ID].rich(), "Imaging", "published snapshots remain immutable")
	field := e.db.EntityField.Create().SetName("Color").SetType(entityfield.TypeText).SetTextValue("Silver").SetEntity(item).SaveX(ctx)
	updated = mutate(func() {
		_, err := e.db.Sql().ExecContext(ctx, "UPDATE entity_fields SET text_value=$1 WHERE id=$2", "Blue", field.ID)
		require.NoError(t, err)
	})
	require.Contains(t, updated.docs[item.ID].rich(), "Blue")
	mutate(func() { e.db.EntityField.DeleteOne(field).ExecX(ctx) })
	updated = mutate(func() { e.db.Entity.UpdateOne(item).ClearTag().SaveX(ctx) })
	require.NotContains(t, updated.docs[item.ID].rich(), "Imaging")
	mutate(func() { e.db.EntityType.UpdateOne(et).SetName("Equipment").SaveX(ctx) })
	mutate(func() { e.db.Entity.UpdateOne(item).SetName("Camera body").SaveX(ctx) })
	updated = mutate(func() { e.db.Entity.DeleteOne(item).ExecX(ctx) })
	require.Empty(t, updated.rows)
}

func TestCollectionSnapshotCommitRollbackAndTransactionBypass(t *testing.T) {
	e, g, et := performanceEngine(t)
	ctx := t.Context()
	item := e.db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(et).SaveX(ctx)
	before, err := e.loadCollection(ctx, g.ID)
	require.NoError(t, err)
	tx, err := e.db.Tx(ctx)
	require.NoError(t, err)
	tx.Entity.UpdateOneID(item.ID).SetName("Uncommitted").SaveX(ctx)
	child := newEmbeddingEngineWithProvider(e.provider, e.settings, tx.Client(), nil, false)
	uncommitted, err := child.loadCollection(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "Uncommitted", uncommitted.rows[0].Name)
	_, ids, err := child.RankEligible(ctx, g.ID, "optics", nil)
	require.NoError(t, err, "positive semantic weight must not read pooled SQL from a transaction")
	require.Empty(t, ids)
	require.NoError(t, child.Close())
	require.NoError(t, tx.Rollback())
	after, err := e.loadCollection(ctx, g.ID)
	require.NoError(t, err)
	require.Same(t, before, after)
	tx, err = e.db.Tx(ctx)
	require.NoError(t, err)
	tx.Entity.UpdateOneID(item.ID).SetName("Committed").SaveX(ctx)
	require.NoError(t, tx.Commit())
	after, err = e.loadCollection(ctx, g.ID)
	require.NoError(t, err)
	require.NotSame(t, before, after)
	require.Equal(t, "Committed", after.rows[0].Name)
}

func TestWarmSnapshotPrivateValueOnExcludedRowStaysLocal(t *testing.T) {
	e, g, et := performanceEngine(t)
	ctx := t.Context()
	visible := e.db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(et).SaveX(ctx)
	private := e.db.Entity.Create().SetName("Case").SetGroup(g).SetEntityType(et).SaveX(ctx)
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	_, err := e.loadCollection(ctx, g.ID)
	require.NoError(t, err)
	_, err = e.db.Sql().ExecContext(ctx, "UPDATE entities SET serial_number=$1 WHERE id=$2", "private alpha", private.ID)
	require.NoError(t, err)
	var photoCalls atomic.Int32
	_, _, err = e.RankEligibleWithImages(ctx, g.ID, "private alpha", []uuid.UUID{visible.ID}, func(context.Context, string, map[uuid.UUID]string) (PhotoRankings, error) {
		photoCalls.Add(1)
		return PhotoRankings{}, nil
	})
	require.NoError(t, err)
	require.Zero(t, photoCalls.Load())
	require.Zero(t, e.provider.(*fakeEmbedProvider).queryCalls)
}

func TestCollectionCacheBoundsAndPreventsOlderPublication(t *testing.T) {
	c := &collectionCache{}
	id := uuid.New()
	newer := &collectionSnapshot{revision: 2, bytes: 1}
	c.put(id, newer)
	c.put(id, &collectionSnapshot{revision: 1, bytes: 1})
	require.Same(t, newer, c.get(id, 2))
	for range collectionCacheEntries {
		c.put(uuid.New(), &collectionSnapshot{bytes: 1})
	}
	require.Nil(t, c.get(id, 2))
	require.Equal(t, collectionCacheEntries, c.lru.Len())
	c.put(uuid.New(), &collectionSnapshot{bytes: collectionCacheBytes})
	require.Equal(t, 1, c.lru.Len())
	c.put(uuid.New(), &collectionSnapshot{bytes: collectionCacheBytes + 1})
	require.Equal(t, 1, c.lru.Len())
}
