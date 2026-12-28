package embed

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

// RequestCapture shares quota and backoff with inference callers while keeping
// capture payloads and provider diagnostics outside the error path.
func RequestCapture(ctx context.Context, limits *InferenceLimits, client *http.Client, req *http.Request, key, model string, limit int64, failure error) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoint := req.URL.String()
	domain := inferenceKey(endpoint, key, model)
	if limits != nil {
		now := time.Now()
		limits.mu.Lock()
		state := limits.domains[domain]
		blocked := now.Before(limits.quota[domain.account]) || (state != nil && (now.Before(state.until) || now.Before(state.hardUntil)))
		limits.mu.Unlock()
		if blocked {
			return nil, failure
		}
		ctx = limits.ForegroundContext(ctx)
	}
	first := true
	return runInference(ctx, endpoint, key, model, failure, func() ([]byte, error) {
		attempt := req.Clone(ctx)
		if !first && req.Body != nil && req.Body != http.NoBody {
			// Production capture requests are constructed from bytes.Reader.
			// Never replay a streaming body that cannot be recreated.
			if req.GetBody == nil {
				return nil, failure
			}
			var err error
			attempt.Body, err = req.GetBody()
			if err != nil {
				return nil, inferenceTransportError(failure, err)
			}
		}
		first = false
		resp, err := client.Do(attempt)
		if err != nil {
			return nil, inferenceTransportError(failure, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if resp.StatusCode != http.StatusOK {
			cause := inferenceTransportError(failure, err)
			// The bounded body may be unreadable or truncated. The HTTP
			// status and Retry-After still determine admission backoff.
			daily := domain.account != "" && dailyQuotaReached(body)
			hard := strings.Contains(sanitizedErrorCode(body), "insufficient_quota")
			return nil, inferenceHTTPError(resp, cause, daily, hard)
		}
		if err != nil || int64(len(body)) > limit {
			return nil, inferenceTransportError(failure, err)
		}
		return body, nil
	})
}
