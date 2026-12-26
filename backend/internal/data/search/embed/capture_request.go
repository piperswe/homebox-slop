package embed

import (
	"context"
	"io"
	"net/http"
	"time"
)

// RequestCapture shares quota and backoff with inference callers while keeping
// capture payloads and provider diagnostics outside the error path.
func RequestCapture(ctx context.Context, limits *InferenceLimits, client *http.Client, req *http.Request, key, model string, limit int64, failure error) ([]byte, error) {
	endpoint := req.URL.String()
	domain := inferenceKey(endpoint, key, model)
	if limits != nil {
		now := time.Now()
		limits.mu.Lock()
		state := limits.domains[domain]
		blocked := now.Before(limits.quota[domain.account]) || (state != nil && now.Before(state.until))
		limits.mu.Unlock()
		if blocked {
			return nil, failure
		}
		ctx = limits.ForegroundContext(ctx)
	}
	return runInference(ctx, endpoint, key, model, failure, func() ([]byte, error) {
		resp, err := client.Do(req)
		if err != nil {
			return nil, inferenceTransportError(failure, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || int64(len(body)) > limit {
			return nil, failure
		}
		if resp.StatusCode != http.StatusOK {
			return nil, inferenceHTTPError(resp, failure, domain.account != "" && dailyQuotaReached(body), false)
		}
		return body, nil
	})
}
