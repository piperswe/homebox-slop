package search

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func shortenBackoff(t *testing.T, debounce, photoDebounce, minBackoff, maxBackoff, photoMax time.Duration) {
	t.Helper()
	origD, origPD, origMin, origMax, origPMax := embeddingReindexDebounce, photoReindexDebounce, embeddingMinBackoff, embeddingMaxBackoff, photoMaxBackoff
	embeddingReindexDebounce = debounce
	photoReindexDebounce = photoDebounce
	embeddingMinBackoff = minBackoff
	embeddingMaxBackoff = maxBackoff
	photoMaxBackoff = photoMax
	t.Cleanup(func() {
		embeddingReindexDebounce = origD
		photoReindexDebounce = origPD
		embeddingMinBackoff = origMin
		embeddingMaxBackoff = origMax
		photoMaxBackoff = origPMax
	})
}

func testRobustPhotoConfig() config.EmbeddingConf {
	return config.EmbeddingConf{
		Experimental:     true,
		ImageSearch:      true,
		ImageEndpoint:    "http://127.0.0.1:1/embed",
		ImageModel:       "mock",
		ImageDimensions:  2,
		ImageCrossModal:  true,
		ImageJoint:       true,
		ImageJointWeight: 1,
	}
}

type hookEmbedProvider struct {
	*fakeEmbedProvider
	onEmbedDocs func() error
}

func (h *hookEmbedProvider) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	if h.onEmbedDocs != nil {
		if err := h.onEmbedDocs(); err != nil {
			return nil, err
		}
	}
	return h.fakeEmbedProvider.EmbedDocuments(ctx, texts)
}

func TestPhotoWorkerWaitsForInitialTextAttemptAndUsesBackgroundContext(t *testing.T) {
	shortenBackoff(t, 10*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond, 80*time.Millisecond, 80*time.Millisecond)
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	_, err := db.Entity.Create().SetName("Wrench").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	var textStarted, textFinished atomic.Bool
	photoSawTextFinished := make(chan bool, 1)
	photoSawBackground := make(chan bool, 1)
	photoRan := make(chan uuid.UUID, 4)

	prov := &hookEmbedProvider{
		fakeEmbedProvider: &fakeEmbedProvider{
			name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3,
			vecFor: func(string) []float32 { return []float32{1, 0} },
		},
		onEmbedDocs: func() error {
			textStarted.Store(true)
			time.Sleep(40 * time.Millisecond)
			textFinished.Store(true)
			// Fail the initial text attempt: photo worker must still proceed.
			return errors.New("transient text failure")
		},
	}

	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, true)
	t.Cleanup(func() { _ = e.Close() })

	e.SetPhotoIndexer(func(ctx context.Context, gid uuid.UUID) error {
		select {
		case photoSawTextFinished <- textFinished.Load():
		default:
		}
		select {
		case photoSawBackground <- embed.BackgroundInference(ctx):
		default:
		}
		photoRan <- gid
		return nil
	})
	e.StartPhotoWorker()
	// Second call must be a no-op.
	e.StartPhotoWorker()

	select {
	case gid := <-photoRan:
		require.Equal(t, g.ID, gid)
	case <-time.After(3 * time.Second):
		t.Fatal("photo worker did not run after initial text attempt")
	}
	require.True(t, textStarted.Load())
	require.True(t, <-photoSawTextFinished, "photo worker started before initial text pass attempt finished")
	require.True(t, <-photoSawBackground, "photo worker must pass BackgroundInference context")
}

func TestAttachmentMutationWakesOnlyPhotoWorker(t *testing.T) {
	shortenBackoff(t, 10*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond, 80*time.Millisecond, 80*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	_, err := db.Entity.Create().SetName("Lamp").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	bus := eventbus.New()
	go func() { _ = bus.Run(ctx) }()

	var textCalls atomic.Int32
	prov := &hookEmbedProvider{
		fakeEmbedProvider: &fakeEmbedProvider{
			name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3,
			vecFor: func(string) []float32 { return []float32{1, 0} },
		},
		onEmbedDocs: func() error {
			textCalls.Add(1)
			return nil
		},
	}

	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, bus, false)
	t.Cleanup(func() { _ = e.Close() })

	photoRan := make(chan uuid.UUID, 4)
	e.SetPhotoIndexer(func(_ context.Context, gid uuid.UUID) error {
		photoRan <- gid
		return nil
	})
	e.StartPhotoWorker()
	// Drain initial startup photo pass.
	select {
	case <-photoRan:
	case <-time.After(2 * time.Second):
		t.Fatal("expected startup photo pass")
	}
	beforeText := textCalls.Load()

	bus.Publish(eventbus.EventAttachmentMutation, eventbus.GroupMutationEvent{GID: g.ID})
	select {
	case gid := <-photoRan:
		require.Equal(t, g.ID, gid)
	case <-time.After(2 * time.Second):
		t.Fatal("expected EventAttachmentMutation to wake photo worker")
	}
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, beforeText, textCalls.Load(), "EventAttachmentMutation must not trigger text embedding")
}

func TestStartPhotoWorkerGatesAndCloseSafety(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}

	// Non-robust / image search disabled: StartPhotoWorker must be a no-op.
	eDisabled := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{}, db, nil, false)
	called := make(chan struct{}, 1)
	eDisabled.SetPhotoIndexer(func(context.Context, uuid.UUID) error {
		called <- struct{}{}
		return nil
	})
	eDisabled.StartPhotoWorker()
	select {
	case <-called:
		t.Fatal("StartPhotoWorker ran when grounded visual search is disabled")
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, eDisabled.Close())

	// Calling StartPhotoWorker after Close must be a no-op and not panic.
	eClosed := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	eClosed.SetPhotoIndexer(func(context.Context, uuid.UUID) error {
		called <- struct{}{}
		return nil
	})
	require.NoError(t, eClosed.Close())
	eClosed.StartPhotoWorker()
	select {
	case <-called:
		t.Fatal("StartPhotoWorker ran after Close")
	case <-time.After(50 * time.Millisecond):
	}
	_ = ctx
}

func TestOversizedGroupSkippedUntilMutated(t *testing.T) {
	shortenBackoff(t, 10*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond, 80*time.Millisecond, 80*time.Millisecond)
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, _ := newTestFixture(t, db)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	var calls atomic.Int32
	e.SetPhotoIndexer(func(context.Context, uuid.UUID) error {
		if calls.Add(1) == 1 {
			return ErrGroundedIndexTooLarge
		}
		return nil
	})
	e.StartPhotoWorker()

	require.Eventually(t, func() bool { return calls.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	time.Sleep(150 * time.Millisecond)
	require.Equal(t, int32(1), calls.Load(), "oversized group must not retry automatically")

	// A new mutation clears the skip and retries the group.
	e.schedulePhotoGroup(g.ID)
	require.Eventually(t, func() bool { return calls.Load() == 2 }, 2*time.Second, 10*time.Millisecond)
	_ = ctx
}

func TestFailingGroupBackoffIsolatedAndPulledForwardByMutation(t *testing.T) {
	shortenBackoff(t, 10*time.Millisecond, 10*time.Millisecond, 25*time.Millisecond, 5*time.Second, 5*time.Second)
	db := openMigratedTestDB(t)
	gBad, _ := newTestFixture(t, db)
	gGood, _ := newTestFixture(t, db)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	var mu sync.Mutex
	var badCalls, goodCalls int
	e.SetPhotoIndexer(func(_ context.Context, gid uuid.UUID) error {
		mu.Lock()
		defer mu.Unlock()
		if gid == gBad.ID {
			badCalls++
			return errors.New("permanent bad image")
		}
		goodCalls++
		return nil
	})
	e.StartPhotoWorker()

	// Wait for gBad to accumulate a long backoff (>> embeddingMinBackoff=25ms).
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return badCalls >= 4 && goodCalls == 1
	}, 3*time.Second, 10*time.Millisecond)

	// Healthy group still processes immediately even while gBad is in long backoff.
	e.schedulePhotoGroup(gGood.ID)
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return goodCalls == 2
	}, 500*time.Millisecond, 10*time.Millisecond)

	// Confirm gBad's backoff is well above embeddingMinBackoff, then pull it forward.
	e.photoWorker.mu.Lock()
	before := e.photoWorker.groupRetries[gBad.ID].nextRetryAt
	e.photoWorker.mu.Unlock()
	require.Greater(t, time.Until(before), 100*time.Millisecond, "expected long backoff on failing group")

	e.photoWorker.schedule(gBad.ID)
	e.photoWorker.mu.Lock()
	after := e.photoWorker.groupRetries[gBad.ID].nextRetryAt
	e.photoWorker.mu.Unlock()
	require.False(t, after.After(time.Now().Add(embeddingMinBackoff+20*time.Millisecond)), "mutation must pull backoff forward")
}

func TestWorkerRateLimitRespectsBackoffFloor(t *testing.T) {
	shortenBackoff(t, 5*time.Millisecond, 5*time.Millisecond, 40*time.Millisecond, 200*time.Millisecond, 200*time.Millisecond)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	db := openMigratedTestDB(t)
	g, _ := newTestFixture(t, db)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	// Create a rate-limit error via applyWorkerRateLimit with zero RetryAt.
	first := e.applyWorkerRateLimit(e.photoWorker, errors.New("429 no retry-after"))
	require.GreaterOrEqual(t, time.Until(first), 20*time.Millisecond, "rate limit without Retry-After must still respect backoff floor")
	second := e.applyWorkerRateLimit(e.photoWorker, errors.New("429 no retry-after"))
	require.True(t, second.After(first), "repeated rate limits must increase backoff floor")
	_ = g
}

func TestRunIndexLoopRetriesOnEnumFailure(t *testing.T) {
	shortenBackoff(t, 5*time.Millisecond, 5*time.Millisecond, 15*time.Millisecond, 40*time.Millisecond, 40*time.Millisecond)
	db := openMigratedTestDB(t)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	w := newIndexWorkerState(5*time.Millisecond, 40*time.Millisecond)
	w.pendingAll = true
	var attempts atomic.Int32
	done := make(chan struct{})
	e.wg.Add(1)
	go e.runIndexLoop(w, nil, nil, func(context.Context) indexAllResult {
		if attempts.Add(1) == 1 {
			return indexAllResult{enumFailed: true, err: errors.New("db temporarily unavailable")}
		}
		close(done)
		return indexAllResult{}
	}, func(context.Context, uuid.UUID) error { return nil }, "test")

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not retry after group enumeration failure")
	}
	require.Equal(t, int32(2), attempts.Load())
}

func TestGroundedIdentitiesUsesAllRowsBeforeFiltering(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, itemType := newTestFixture(t, db)
	locType, err := db.EntityType.Create().SetName("Location").SetGroup(g).SetIsLocation(true).Save(ctx)
	require.NoError(t, err)
	home, err := db.Entity.Create().SetName("Home").SetGroup(g).SetEntityType(locType).Save(ctx)
	require.NoError(t, err)
	office, err := db.Entity.Create().SetName("Office").SetGroup(g).SetEntityType(locType).SetParent(home).Save(ctx)
	require.NoError(t, err)
	item, err := db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(itemType).SetParent(office).Save(ctx)
	require.NoError(t, err)
	archived, err := db.Entity.Create().SetName("Old Camera").SetGroup(g).SetEntityType(itemType).SetArchived(true).Save(ctx)
	require.NoError(t, err)

	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	identities, err := e.GroundedIdentities(ctx, g.ID)
	require.NoError(t, err)
	require.Contains(t, identities, item.ID)
	require.Contains(t, identities[item.ID], "Office", "location path must be built from parent rows before filtering")
	require.NotContains(t, identities, office.ID)
	require.NotContains(t, identities, home.ID)
	require.NotContains(t, identities, archived.ID)
}

func TestPersistGroundedIgnoresMissingEntityOrAttachment(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("Box").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	photo, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("p").SetPath("p").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, testRobustPhotoConfig(), db, nil, false)
	t.Cleanup(func() { _ = e.Close() })

	// Missing attachment must not fail with a foreign-key error.
	require.NoError(t, e.persistGrounded(ctx, g.ID, item.ID, uuid.New(), "missing-att", []float32{1, 0}))
	// Missing entity must not fail with a foreign-key error.
	require.NoError(t, e.persistGrounded(ctx, g.ID, uuid.New(), photo.ID, "missing-ent", []float32{1, 0}))
	// Valid entity + attachment persists normally.
	require.NoError(t, e.persistGrounded(ctx, g.ID, item.ID, photo.ID, "valid-key", []float32{1, 0}))
	vec, ok, err := e.persistedGrounded(ctx, g.ID, "valid-key")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, []float32{1, 0}, vec)
}
