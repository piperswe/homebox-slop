package garageadapter

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBMWBudgetSharedAcrossRuns(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	first, err := openBMWBudget(ctx, dir)
	require.NoError(t, err)
	defer func() { _ = first.Close() }()
	second, err := openBMWBudget(ctx, dir)
	require.NoError(t, err)
	defer func() { _ = second.Close() }()
	now := time.Date(2026, 12, 25, 0, 0, 0, 123, time.UTC)
	var wg sync.WaitGroup
	errs := make(chan error, 60)
	for i := range cap(errs) {
		budget := first
		if i%2 != 0 {
			budget = second
		}
		wg.Go(func() { errs <- budget.reserve(ctx, now) })
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else {
			var throttle *BMWThrottle
			require.ErrorAs(t, err, &throttle)
			require.True(t, throttle.RetryAt.Equal(now.Add(24*time.Hour)))
		}
	}
	require.Equal(t, 50, accepted)
	require.Error(t, first.reserve(ctx, now.Add(24*time.Hour-time.Nanosecond)))
	require.NoError(t, first.reserve(ctx, now.Add(24*time.Hour)))
}

func TestBMWThrottledRequestAndRetrySpendBudget(t *testing.T) {
	dir := t.TempDir()
	consent := BMWConsent{VIN: "XXXXXXXXXXXX00001", ContainerID: "demo", AccessToken: "fixture-token"}
	stamp := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			t.Error("request exceeded the fixture budget")
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	budget, err := openBMWBudget(t.Context(), dir)
	require.NoError(t, err)
	for range 48 {
		require.NoError(t, budget.reserve(t.Context(), stamp))
	}
	reader := NewBMW(budget)
	reader.origin = server.URL
	reader.now = func() time.Time { return stamp }
	_, err = reader.Read(t.Context(), consent)
	var throttle *BMWThrottle
	require.ErrorAs(t, err, &throttle)
	require.True(t, throttle.RetryAt.Equal(stamp.Add(2*time.Minute)))
	require.NoError(t, budget.Close())

	budget, err = openBMWBudget(t.Context(), dir)
	require.NoError(t, err)
	defer func() { _ = budget.Close() }()
	reader.budget = budget
	reader.now = func() time.Time { return stamp.Add(time.Minute) }
	_, err = reader.Read(t.Context(), consent)
	require.ErrorAs(t, err, &throttle)
	require.EqualValues(t, 1, calls.Load())
	reader.now = func() time.Time { return stamp.Add(2 * time.Minute) }
	_, err = reader.Read(t.Context(), consent)
	require.ErrorContains(t, err, "503")
	require.NotErrorAs(t, err, &throttle)
	_, err = reader.Read(t.Context(), consent)
	require.ErrorAs(t, err, &throttle)
	require.EqualValues(t, 2, calls.Load())
	require.NotContains(t, throttle.Error(), consent.VIN)
	require.NotContains(t, throttle.Error(), consent.AccessToken)
	require.True(t, bmwRetryAt("", stamp).Equal(stamp.Add(24*time.Hour)))
	require.True(t, bmwRetryAt(strings.TrimSpace(stamp.Add(time.Hour).Format(http.TimeFormat)), stamp).Equal(stamp.Add(time.Hour)))
}
