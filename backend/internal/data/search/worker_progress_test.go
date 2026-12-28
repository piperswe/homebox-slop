package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestContinuousWorkerProgressFailureAndRecovery(t *testing.T) {
	shortenBackoff(t, 10*time.Millisecond, 10*time.Millisecond, 250*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond)
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	other, _ := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("synthetic-private-item").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	photo, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("synthetic photo").
		SetPath(g.ID.String() + "/documents/test.png").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	var imageData bytes.Buffer
	require.NoError(t, png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	var mode atomic.Int32
	mode.Store(http.StatusForbidden)
	var textCalls, photoCalls atomic.Int32
	// Both real provider adapters receive loopback-only, synthetic responses.
	textServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		textCalls.Add(1)
		if status := int(mode.Load()); status != http.StatusOK {
			http.Error(w, `{"error":{"message":"synthetic-secret-echo"}}`, status)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]}]}`)
	}))
	defer textServer.Close()
	photoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		photoCalls.Add(1)
		if status := int(mode.Load()); status != http.StatusOK {
			http.Error(w, `synthetic-secret-echo`, status)
			return
		}
		_, _ = fmt.Fprint(w, `{"model":"mock","embedding":[1,0]}`)
	}))
	defer photoServer.Close()
	cfg := testRobustPhotoConfig()
	cfg.Provider = embed.ProviderOpenAI
	cfg.BaseURL = textServer.URL + "/v1"
	cfg.APIKey = "synthetic-api-secret"
	cfg.Model = "synthetic-text-model"
	cfg.Dimensions = 2
	cfg.ImageEndpoint = photoServer.URL
	cfg.ImageAPIKey = "synthetic-image-secret"
	prov, err := embed.NewProvider(cfg)
	require.NoError(t, err)
	e := newEmbeddingEngineWithProvider(prov, cfg, db, nil, true)
	defer func() { _ = e.Close() }()
	e.SetPhotoIndexer(func(ctx context.Context, gid uuid.UUID) error {
		if gid != g.ID {
			return nil
		}
		identities, err := e.GroundedIdentities(ctx, gid)
		if err != nil {
			return err
		}
		_, err = e.GroundedPhotoVector(ctx, gid, item.ID, photo.ID, photo.Path, identities[item.ID], true, func() ([]byte, error) { return imageData.Bytes(), nil })
		return err
	})
	e.StartPhotoWorker()
	progress := func() IndexProgress {
		out, err := e.Progress(ctx, g.ID)
		require.NoError(t, err)
		return out
	}
	waitFor := func(state, failure string) IndexProgress {
		t.Helper()
		var out IndexProgress
		require.Eventually(t, func() bool {
			out = progress()
			// Counts and worker state are sampled independently by the read-only
			// endpoint; if completion happened between the reads, the next poll
			// must report both completed coverage and idle success together.
			if state == "idle" && (!out.Text.Ready || !out.Photos.Ready) {
				return false
			}
			return out.Text.Worker.State == state && out.Text.Worker.Failure == failure && out.Photos.Worker.State == state && out.Photos.Worker.Failure == failure && (failure == "" || (out.Text.Worker.NextRetryAt != nil && out.Photos.Worker.NextRetryAt != nil))
		}, 5*time.Second, 10*time.Millisecond)
		return out
	}
	blocked := waitFor("blocked", "provider_access")
	for _, counts := range []IndexCounts{blocked.Text, blocked.Photos} {
		require.Equal(t, 1, counts.Total)
		require.Zero(t, counts.Indexed)
		require.NotNil(t, counts.Worker.LastAttemptAt)
		require.Nil(t, counts.Worker.LastSuccessAt)
	}
	encoded, err := json.Marshal(blocked)
	require.NoError(t, err)
	for _, secret := range []string{"synthetic-secret-echo", "synthetic-api-secret", "synthetic-image-secret", "synthetic-private-item", "synthetic-text-model", g.ID.String(), item.ID.String(), photo.ID.String()} {
		require.NotContains(t, string(encoded), secret)
	}
	foreign, err := e.Progress(ctx, other.ID)
	require.NoError(t, err)
	require.Empty(t, foreign.Text.Worker.Failure)
	require.Empty(t, foreign.Photos.Worker.Failure)
	require.Nil(t, foreign.Text.Worker.NextRetryAt)
	require.Nil(t, foreign.Photos.Worker.NextRetryAt)
	require.Zero(t, foreign.Text.Total)
	require.Zero(t, foreign.Photos.Total)
	mode.Store(http.StatusOK)
	ready := waitFor("idle", "")
	for _, counts := range []IndexCounts{ready.Text, ready.Photos} {
		require.True(t, counts.Ready)
		require.Equal(t, 1, counts.Indexed)
		require.NotNil(t, counts.Worker.LastSuccessAt)
		require.Nil(t, counts.Worker.NextRetryAt)
	}
	beforeText, beforePhoto := textCalls.Load(), photoCalls.Load()
	_ = progress()
	require.Equal(t, beforeText, textCalls.Load(), "progress must not invoke text inference")
	require.Equal(t, beforePhoto, photoCalls.Load(), "progress must not invoke photo inference")
	mode.Store(http.StatusInternalServerError)
	_, err = db.Entity.UpdateOneID(item.ID).SetName("Updated synthetic item").Save(ctx)
	require.NoError(t, err)
	e.scheduleGroup(g.ID)
	delayed := waitFor("backing_off", "provider_unavailable")
	for _, counts := range []IndexCounts{delayed.Text, delayed.Photos} {
		require.NotNil(t, counts.Worker.LastSuccessAt, "retain previous successful indexing pass during failure")
		require.NotNil(t, counts.Worker.NextRetryAt)
	}
	mode.Store(http.StatusOK)
	recovered := waitFor("idle", "")
	require.True(t, recovered.Text.Ready)
	require.True(t, recovered.Photos.Ready)
	require.True(t, recovered.Text.Worker.LastSuccessAt.After(*ready.Text.Worker.LastSuccessAt))
	require.True(t, recovered.Photos.Worker.LastSuccessAt.After(*ready.Photos.Worker.LastSuccessAt))
}

func TestWorkerProgressRateLimitDoesNotLeakAnotherCollectionsAttempt(t *testing.T) {
	w := newIndexWorkerState(0, time.Minute)
	first, second, idle := uuid.New(), uuid.New(), uuid.New()
	// Exercise the real provider adapter's typed response, including Retry-After.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		http.Error(w, "synthetic-secret", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	p, err := embed.NewProvider(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: srv.URL + "/v1", Model: "mock", Dimensions: 2})
	require.NoError(t, err)
	e := &EmbeddingEngine{}
	err = w.runGroup(context.Background(), first, func(ctx context.Context, _ uuid.UUID) error {
		_, err := p.EmbedDocuments(ctx, []string{"synthetic text"})
		return err
	})
	require.Error(t, err)
	require.Equal(t, http.StatusTooManyRequests, embed.ProviderHTTPStatus(err))
	e.recordGroupFailure(w, first, err, "test")
	w.schedule(second)
	limited := w.progress(first, true)
	require.Equal(t, "backing_off", limited.State)
	require.Equal(t, "rate_limited", limited.Failure)
	require.NotNil(t, limited.LastAttemptAt)
	require.True(t, limited.NextRetryAt.After(time.Now().Add(time.Minute)))
	queued := w.progress(second, true)
	require.Equal(t, "backing_off", queued.State)
	require.Empty(t, queued.Failure)
	require.Nil(t, queued.LastAttemptAt)
	require.Nil(t, queued.LastSuccessAt)
	require.Equal(t, limited.NextRetryAt, queued.NextRetryAt)
	untouched := w.progress(idle, false)
	require.Equal(t, "idle", untouched.State)
	require.Nil(t, untouched.NextRetryAt)
	require.Nil(t, untouched.LastAttemptAt)
	require.Empty(t, untouched.Failure)
}

func TestWorkerProgressActiveAndQueued(t *testing.T) {
	w := newIndexWorkerState(0, time.Minute)
	active, waiting := uuid.New(), uuid.New()
	w.schedule(waiting)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- w.runGroup(context.Background(), active, func(context.Context, uuid.UUID) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	working := w.progress(active, true)
	queued := w.progress(waiting, true)
	close(release)
	require.NoError(t, <-done)
	require.Equal(t, "working", working.State)
	require.NotNil(t, working.LastAttemptAt)
	require.Nil(t, working.LastSuccessAt)
	require.Equal(t, "queued", queued.State)
	require.Nil(t, queued.LastAttemptAt)
	require.Equal(t, "idle", w.progress(active, false).State)
	require.NotNil(t, w.progress(active, false).LastSuccessAt)
}

func TestPhotoProviderRateLimitCategory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		http.Error(w, "synthetic-secret", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	cfg := testRobustPhotoConfig()
	cfg.ImageEndpoint = srv.URL
	p := embed.NewHTTPImageProvider(cfg)
	w := newIndexWorkerState(0, time.Minute)
	gid := uuid.New()
	err := w.runGroup(context.Background(), gid, func(ctx context.Context, _ uuid.UUID) error {
		_, err := p.EmbedText(ctx, "synthetic item")
		return err
	})
	require.ErrorIs(t, err, embed.ErrImageProvider)
	require.Equal(t, http.StatusTooManyRequests, embed.ProviderHTTPStatus(err))
	(&EmbeddingEngine{}).recordGroupFailure(w, gid, err, "test")
	progress := w.progress(gid, true)
	require.Equal(t, "backing_off", progress.State)
	require.Equal(t, "rate_limited", progress.Failure)
	require.True(t, progress.NextRetryAt.After(time.Now().Add(time.Minute)))
}
