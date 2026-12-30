package ai

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

func TestPhotoAdmission(t *testing.T) {
	mock := &encoder{}
	entered := make(chan struct{}, 5)
	resume := make(chan struct{})
	r := admissionRoute(t, func(w http.ResponseWriter, req *http.Request) {
		entered <- struct{}{}
		select {
		case <-resume:
			mock.ServeHTTP(w, req)
		case <-req.Context().Done():
		}
	})
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	r.connection.Concurrency = 4
	r.target.Provider = providerGemini
	r.profile = imageProfile("google/gemini-embedding-2")
	r.feature = FeaturePhotos
	photos := Binding{route: r, data: []string{FeaturePhotos}}.Images()
	rt := r.runtime
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	signals := make(chan error, 2)
	bg := embed.OnInferenceWait(rt.limits.Context(ctx, true), func(err error) { signals <- err })
	done := make(chan error, 5)
	run := func(c context.Context) {
		_, err := photos.EmbedImage(c, synthetic())
		done <- err
	}
	arrived := func() {
		t.Helper()
		select {
		case <-entered:
		case err := <-done:
			t.Fatalf("finished before admission: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for range 4 {
		go run(bg)
	}
	for range 3 {
		arrived()
	}
	select {
	case err := <-signals:
		require.ErrorIs(t, err, errAdmission)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go run(ctx)
	arrived()
	require.Empty(t, signals)
	unblock()
	for range 5 {
		require.NoError(t, <-done)
	}
	require.NoError(t, <-signals)
	require.Len(t, mock.seen(), 5)
	require.Zero(t, rt.queued)
	require.Empty(t, rt.pools)
}

func TestManagedAdmissionTimeout(t *testing.T) {
	mock := &encoder{}
	r := admissionRoute(t, mock.ServeHTTP)
	r.connection.Timeout = 1
	r.profile.Dimensions = 8
	rt := r.runtime
	bg := rt.limits.Context(t.Context(), true)
	_, release, err := r.acquire(bg)
	require.NoError(t, err)
	done := make(chan error, 2)
	text := Binding{route: r}.Text()
	go func() {
		_, err := embed.IndexDocuments(bg, text, 10*time.Millisecond, []string{"test"})
		done <- err
	}()
	r.target.Provider = providerGemini
	r.profile = imageProfile("google/gemini-embedding-2")
	r.feature = FeaturePhotos
	photos := Binding{route: r, data: []string{FeaturePhotos}}.Images()
	go func() {
		_, err := photos.EmbedImage(bg, synthetic())
		done <- err
	}()
	require.Eventually(t, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return rt.queued == 2
	}, time.Second, time.Millisecond)
	// Both the text index timeout and connection timeout elapse in the queue.
	select {
	case err := <-done:
		t.Fatalf("request finished while queued: %v", err)
	case <-time.After(1100 * time.Millisecond):
	}
	var count int
	require.NoError(t, rt.db.QueryRow("SELECT count(*) FROM ai_usage").Scan(&count))
	require.Zero(t, count)
	release()
	for range 2 {
		require.NoError(t, <-done)
	}
	require.Len(t, mock.seen(), 2)
	require.Empty(t, rt.pools)
}

func TestAdmissionLostLease(t *testing.T) {
	r := admissionRoute(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	rt := r.runtime
	ctx, cancel := context.WithTimeout(rt.limits.Context(t.Context(), true), 5*time.Second)
	defer cancel()
	r.pending, r.draft, r.lease = true, false, "worker"
	r.profile.Operation = opList
	gid := r.scope.Group
	_, err := rt.db.Exec("INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,1,1,'{}')", gid)
	require.NoError(t, err)
	_, err = rt.db.Exec("UPDATE ai_settings SET pending_revision=1 WHERE group_id=$1", gid)
	require.NoError(t, err)
	_, err = rt.db.Exec("INSERT INTO ai_index_jobs(group_id,revision,request_key,status,lease,lease_until) VALUES($1,1,'test','running','worker',$2)", gid, rt.now().Unix()+90)
	require.NoError(t, err)
	_, release, err := r.acquire(ctx)
	require.NoError(t, err)
	defer release()
	waiting := make(chan struct{})
	ctx = embed.OnInferenceWait(ctx, func(err error) {
		if err != nil {
			close(waiting)
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := r.request(ctx, outbound{endpoint: r.target.Endpoint, limit: 1024}, nil)
		done <- err
	}()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("not queued: %v", err)
	}
	_, err = rt.db.Exec("UPDATE ai_index_jobs SET status='paused',lease='' WHERE group_id=$1", gid)
	require.NoError(t, err)
	require.ErrorIs(t, <-done, ErrConflict)
	require.Zero(t, rt.queued)
	var count int
	require.NoError(t, rt.db.QueryRow("SELECT count(*) FROM ai_usage").Scan(&count))
	require.Zero(t, count)
}

func TestAdmissionRetryAndQuota(t *testing.T) {
	calls := make(chan int, 2)
	calls <- http.StatusServiceUnavailable
	calls <- http.StatusTooManyRequests
	close(calls)
	r := admissionRoute(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(<-calls)
	})
	rt := r.runtime
	r.connection.Attempts = 2
	rt.attempts = rate.NewLimiter(2, 2)
	ctx, cancel := context.WithTimeout(rt.limits.Context(t.Context(), true), 5*time.Second)
	defer cancel()
	_, err := r.request(ctx, outbound{endpoint: r.target.Endpoint, limit: 1024}, nil)
	require.True(t, embed.IsRateLimited(err), "%v", err)
	require.Empty(t, calls)
	require.Empty(t, rt.pools)
	gid := r.scope.Group
	_, dbErr := rt.db.Exec("INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,1,1,'{}')", gid)
	require.NoError(t, dbErr)
	snap := Snapshot{scope: r.scope, Revision: 1, lease: "worker"}
	for _, tc := range []struct {
		cause  error
		status string
		code   string
	}{
		{err, jobRetrying, "quota"}, {ErrQuota, jobPaused, "daily"}, {ErrBudget, jobPaused, "budget"},
		{quotaError(limitProfile), jobPaused, "daily_profile"},
		// Issue 1613: failures of HomeBox's own records are not allowances.
		{reservationRollover, jobRetrying, "rollover"}, {reservationMismatch, jobRetrying, "reservation"},
		{&accountingError{op: opReserve, contended: true}, jobRetrying, "contention"},
		{&accountingError{op: opAttempt}, jobRetrying, "accounting"},
		{errPending, jobPaused, "unrecorded"},
	} {
		_, dbErr = rt.db.Exec("INSERT OR REPLACE INTO ai_index_jobs(group_id,revision,request_key,status,lease) VALUES($1,1,'test','running','worker')", gid)
		require.NoError(t, dbErr)
		rt.runBuild(ctx, snap, 0, func(context.Context, Snapshot) (JobProgress, error) { return JobProgress{}, tc.cause })
		job, jobErr := rt.Job(ctx, gid)
		require.NoError(t, jobErr)
		require.Equal(t, tc.status, job.Status)
		require.Equal(t, tc.code, job.Failure)
		if tc.status == jobRetrying {
			require.Greater(t, job.RetryAt, rt.now().Unix())
			continue
		}
		// Nothing starts a paused job by itself, so it names no time.
		require.Zero(t, job.RetryAt)
		var stored int64
		require.NoError(t, rt.db.QueryRow("SELECT retry_at FROM ai_index_jobs WHERE group_id=$1", gid).Scan(&stored))
		require.Zero(t, stored)
	}
	// A job paused by an older version stored the time it stopped.
	_, dbErr = rt.db.Exec("UPDATE ai_index_jobs SET status='paused',failure='daily',retry_at=$1 WHERE group_id=$2", rt.now().Unix(), gid)
	require.NoError(t, dbErr)
	job, jobErr := rt.Job(ctx, gid)
	require.NoError(t, jobErr)
	require.Equal(t, "daily", job.Failure)
	require.Zero(t, job.RetryAt)
}
