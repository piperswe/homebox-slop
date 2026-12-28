package search

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

// IndexWorkerProgress is a collection-scoped, in-memory view of the background
// worker. Only fixed categories and timestamps are exposed; never error text,
// model/provider identifiers, item content or credentials.
type IndexWorkerProgress struct {
	State         string     `json:"state"                   enums:"idle,queued,working,backing_off,blocked"`
	Failure       string     `json:"failure,omitempty"       enums:"provider_access,rate_limited,provider_unavailable,provider_rejected,timeout,index_limit,index_error"`
	LastAttemptAt *time.Time `json:"lastAttemptAt,omitempty"`
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty"`
	NextRetryAt   *time.Time `json:"nextRetryAt,omitempty"`
}

type indexGroupStatus struct {
	active        bool
	failure       string
	lastAttemptAt time.Time
	lastSuccessAt time.Time
}

func indexFailure(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrGroundedIndexTooLarge) {
		return "index_limit"
	}
	if errors.Is(err, embed.ErrCredentialsUnavailable) {
		return "provider_access"
	}
	status := embed.ProviderHTTPStatus(err)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusForbidden:
		return "provider_access"
	case status == http.StatusTooManyRequests:
		return "rate_limited"
	case status >= 500:
		return "provider_unavailable"
	case status >= 400:
		return "provider_rejected"
	case embed.IsRateLimited(err):
		return "rate_limited"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "index_error"
	}
}

func blockedIndexFailure(failure string) bool {
	return failure == "provider_access" || failure == "provider_rejected" || failure == "index_limit"
}

// runGroup records only this worker's attempts (manual reindexing passes a nil
// worker). The worker is serialized, so one group's completion cannot clear
// another group's previous failure or timestamps.
func (w *indexWorkerState) runGroup(ctx context.Context, gid uuid.UUID, index func(context.Context, uuid.UUID) error) error {
	if w == nil {
		return index(ctx, gid)
	}
	w.mu.Lock()
	state := w.status[gid]
	delete(w.claimedGroups, gid)
	state.active = true
	state.lastAttemptAt = time.Now().UTC()
	w.status[gid] = state
	w.mu.Unlock()
	err := index(ctx, gid)
	w.mu.Lock()
	state = w.status[gid]
	state.active = false
	state.failure = indexFailure(err)
	if err == nil {
		state.lastSuccessAt = time.Now().UTC()
		delete(w.groupRetries, gid)
		delete(w.tooLargeLogged, gid)
	}
	w.status[gid] = state
	w.mu.Unlock()
	return err
}

func optionalTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

func (w *indexWorkerState) progress(gid uuid.UUID, incomplete bool) *IndexWorkerProgress {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	state := w.status[gid]
	out := &IndexWorkerProgress{State: "idle", Failure: state.failure, LastAttemptAt: optionalTime(state.lastAttemptAt), LastSuccessAt: optionalTime(state.lastSuccessAt)}
	if state.active {
		out.State = "working"
		return out
	}
	_, queued := w.pendingGroups[gid]
	_, claimed := w.claimedGroups[gid]
	queued = queued || claimed || (incomplete && (w.pendingAll || w.fullPass))
	if retry := w.groupRetries[gid].nextRetryAt; retry.After(now) && queued {
		out.NextRetryAt = optionalTime(retry.UTC())
	}
	// A shared provider throttle affects only this collection's queued work;
	// do not copy another group's failure or attempt timestamps.
	if queued && w.globalRetryAt.After(now) && (out.NextRetryAt == nil || w.globalRetryAt.After(*out.NextRetryAt)) {
		out.NextRetryAt = optionalTime(w.globalRetryAt.UTC())
	}
	switch {
	case blockedIndexFailure(state.failure):
		out.State = "blocked"
	case out.NextRetryAt != nil || state.failure != "":
		out.State = "backing_off"
	case queued:
		out.State = "queued"
	}
	return out
}
