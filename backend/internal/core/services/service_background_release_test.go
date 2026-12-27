package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReleasePollPublishesCompleteSnapshots(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tag, date := "a", "2025-01-01T00:00:00Z"
		if r.URL.Path == "/b" {
			tag, date = "b", "2025-02-01T00:00:00Z"
		}
		_, _ = fmt.Fprintf(w, `{"tag_name":%q,"published_at":%q}`, tag, date)
	}))
	defer srv.Close()
	svc := &BackgroundService{}
	ctx := context.Background()
	client := &http.Client{Timeout: releasePollTimeout}
	require.NoError(t, svc.fetchLatestGithubRelease(ctx, client, srv.URL+"/a"))
	a := Latest{Version: "a", Date: "2025-01-01 00:00:00 +0000 UTC"}
	b := Latest{Version: "b", Date: "2025-02-01 00:00:00 +0000 UTC"}
	assert.Equal(t, a, svc.GetLatestVersion())

	var checks sync.WaitGroup
	errs := make(chan error, 3)
	for _, path := range []string{"/a", "/b"} {
		checks.Go(func() {
			for range 10 {
				if err := svc.fetchLatestGithubRelease(ctx, client, srv.URL+path); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	checks.Go(func() {
		for range 1000 {
			got := svc.GetLatestVersion()
			if got != a && got != b {
				errs <- fmt.Errorf("partial release snapshot: %+v", got)
				return
			}
		}
	})
	checks.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func TestReleasePollHonorsTimeoutAndCancellation(t *testing.T) {
	started := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	svc := &BackgroundService{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- svc.fetchLatestGithubRelease(ctx, &http.Client{Timeout: releasePollTimeout}, srv.URL)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("release request did not begin")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("release request ignored worker cancellation")
	}
	err := svc.fetchLatestGithubRelease(context.Background(), &http.Client{Timeout: 100 * time.Millisecond}, srv.URL)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, svc.GetLatestVersion())
}
