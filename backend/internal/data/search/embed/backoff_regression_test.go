package embed

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInferenceHardCooldownEffectiveRetry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		daily bool
	}{{"hard", false}, {"daily quota", true}} {
		t.Run(tc.name, func(t *testing.T) {
			limits := NewInferenceLimits(4)
			const endpoint = "https://api.cloudflare.com/client/v4/accounts/fixture/ai/v1/embeddings"
			domain := inferenceKey(endpoint, "fixture", "text")
			fg := limits.Context(t.Context(), false)
			bg := limits.Context(t.Context(), true)
			epoch, err := limits.admit(fg, inferenceFrom(fg), domain, ErrImageProvider)
			require.NoError(t, err)
			now := time.Now()
			later, earlier := now.Add(time.Hour), now.Add(time.Minute)
			first := limits.finish(false, domain, epoch, fg, &inferenceDelay{cause: ErrImageProvider, hard: true, dailyQuota: tc.daily, rateLimit: true, at: later})
			require.Equal(t, later, RetryAt(first))
			second := limits.finish(false, domain, epoch, fg, &inferenceDelay{cause: ErrImageProvider, hard: true, dailyQuota: tc.daily, rateLimit: true, at: earlier})
			require.Equal(t, later, RetryAt(second))
			for _, ctx := range []context.Context{fg, bg} {
				_, err := limits.admit(ctx, inferenceFrom(ctx), domain, ErrImageProvider)
				require.ErrorIs(t, err, ErrImageProvider)
				require.True(t, InferenceSuppressed(err))
				require.Equal(t, later, RetryAt(err))
				peer := inferenceKey(endpoint, "different-key", "photo")
				epoch, err := limits.admit(ctx, inferenceFrom(ctx), peer, ErrImageProvider)
				if tc.daily {
					require.True(t, InferenceSuppressed(err))
					require.Equal(t, later, RetryAt(err))
				} else {
					require.NoError(t, err)
					require.NoError(t, limits.finish(inferenceFrom(ctx).background, peer, epoch, ctx, nil))
				}
			}
		})
	}
}

func TestInferenceExplicitQuotaNon429(t *testing.T) {
	for _, tc := range []struct {
		status      int
		daily, hard bool
	}{
		{http.StatusPaymentRequired, false, true}, {http.StatusForbidden, false, true}, {http.StatusBadRequest, true, false}, {http.StatusForbidden, true, false},
	} {
		resp := &http.Response{StatusCode: tc.status, Header: make(http.Header)}
		err := inferenceHTTPError(resp, ErrImageProvider, tc.daily, tc.hard)
		require.ErrorIs(t, err, ErrImageProvider)
		require.True(t, IsRateLimited(err))
		require.Equal(t, tc.status, ProviderHTTPStatus(err))
		if tc.daily {
			require.Equal(t, time.Now().UTC().Truncate(24*time.Hour).Add(24*time.Hour), RetryAt(err))
		}
	}
}

func TestCaptureRetryReplaysDocument(t *testing.T) {
	limits := NewInferenceLimits(2)
	ctx := limits.Context(t.Context(), true)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.invalid/capture", bytes.NewBufferString("fixture-document"))
	require.NoError(t, err)
	calls := 0
	client := &http.Client{Transport: geminiRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		data, readErr := io.ReadAll(req.Body)
		require.NoError(t, readErr)
		require.Equal(t, "fixture-document", string(data))
		_ = req.Body.Close()
		rec := httptest.NewRecorder()
		if calls == 1 {
			rec.Header().Set("Retry-After", "1")
			rec.WriteHeader(http.StatusTooManyRequests)
		} else {
			_, _ = rec.WriteString("result")
		}
		return rec.Result(), nil
	})}
	result, err := RequestCapture(ctx, limits, client, request, "fixture", "model", 32, ErrImageProvider)
	require.NoError(t, err)
	require.Equal(t, "result", string(result))
	require.Equal(t, 2, calls)
}

type captureBrokenBody struct{ err error }

func (r captureBrokenBody) Read([]byte) (int, error) { return 0, r.err }
func (captureBrokenBody) Close() error               { return nil }

func TestCaptureBadResponsesPreserveStatusAndTimeout(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		status                     int
		body                       io.ReadCloser
		wantTimeout, wantRateLimit bool
	}{
		{"oversized 200", 200, io.NopCloser(strings.NewReader(strings.Repeat("x", 33))), false, false},
		{"oversized 429", 429, io.NopCloser(strings.NewReader(strings.Repeat("x", 33))), false, true},
		{"broken 503", 503, captureBrokenBody{errors.New("private body diagnostic")}, false, true},
		{"timeout 200", 200, captureBrokenBody{context.DeadlineExceeded}, true, false},
		{"timeout 429", 429, captureBrokenBody{context.DeadlineExceeded}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.invalid/capture", bytes.NewBufferString("private"))
			require.NoError(t, err)
			client := &http.Client{Transport: geminiRoundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": {"120"}}, Body: tc.body}, nil
			})}
			_, err = RequestCapture(ctx, nil, client, req, "fixture", "model", 32, ErrImageProvider)
			require.ErrorIs(t, err, ErrImageProvider)
			require.Equal(t, tc.wantTimeout, errors.Is(err, context.DeadlineExceeded))
			require.Equal(t, tc.wantRateLimit, IsRateLimited(err))
			require.NotContains(t, err.Error(), "private")
			if tc.status >= 400 {
				require.Equal(t, tc.status, ProviderHTTPStatus(err))
			}
		})
	}
}

func TestCapturePrecheckHardCooldownAndCanceledContext(t *testing.T) {
	limits := NewInferenceLimits(4)
	endpoint := "https://example.invalid/capture"
	domain := inferenceKey(endpoint, "fixture", "model")
	ctx := limits.Context(t.Context(), false)
	_, err := limits.admit(ctx, inferenceFrom(ctx), domain, ErrImageProvider)
	require.NoError(t, err)
	_ = limits.finish(false, domain, 0, ctx, &inferenceDelay{cause: ErrImageProvider, hard: true, rateLimit: true, at: time.Now().Add(time.Hour)})
	client := &http.Client{Transport: geminiRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("sent during hard cooldown")
		return nil, errors.New("unexpected request")
	})}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString("fixture"))
	require.NoError(t, err)
	_, err = RequestCapture(ctx, limits, client, req, "fixture", "model", 32, ErrImageProvider)
	require.ErrorIs(t, err, ErrImageProvider)
	// Ordinary backoff must also preserve a canceled caller's identity rather
	// than returning the generic capture precheck failure.
	limits.domains[domain].hardUntil = time.Time{}
	limits.domains[domain].until = time.Now().Add(time.Hour)
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = RequestCapture(cancelCtx, limits, client, req, "fixture", "model", 32, ErrImageProvider)
	require.ErrorIs(t, err, context.Canceled)
}

func TestCaptureQuotaSharedWithInference(t *testing.T) {
	limits := NewInferenceLimits(4)
	ctx := limits.Context(t.Context(), false)
	const endpoint = "https://api.cloudflare.com/client/v4/accounts/fixture/ai/run/model"
	const quotaBody = `{"success":false,"errors":[{"code":3036}]}`
	client := &http.Client{Transport: geminiRoundTrip(func(*http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusForbidden)
		_, _ = rec.WriteString(quotaBody + strings.Repeat(" ", 32))
		return rec.Result(), nil
	})}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString("fixture"))
	require.NoError(t, err)
	_, err = RequestCapture(ctx, limits, client, req, "fixture", "model", int64(len(quotaBody)), ErrImageProvider)
	require.ErrorIs(t, err, ErrImageProvider)
	require.True(t, IsRateLimited(err))
	require.Equal(t, http.StatusForbidden, ProviderHTTPStatus(err))
	want := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	require.Equal(t, want, RetryAt(err))
	for _, background := range []bool{false, true} {
		_, err := runInference(limits.Context(t.Context(), background), endpoint, "another-key", "another-model", ErrImageProvider, func() (int, error) {
			t.Error("sent request during account cooldown")
			return 0, nil
		})
		require.True(t, InferenceSuppressed(err))
		require.Equal(t, want, RetryAt(err))
	}
}
