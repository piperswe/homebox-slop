package docextract

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

type limiter struct {
	preparationMu sync.Mutex
	preparations  [2]struct{ tenant, principal uuid.UUID }
}

var shared limiter

type admissionKey struct{}

// Acquire bounds a complete preparation, including every Poppler subprocess.
// Pass the returned context through Describe and Prepare for a shared deadline.
func Acquire(ctx context.Context, gid, uid uuid.UUID, timeout time.Duration) (context.Context, func(), error) {
	c := &shared
	slot, err := c.claimPreparation(ctx, gid, uid)
	if err != nil {
		return ctx, nil, err
	}
	bounded, cancel := context.WithTimeout(context.WithValue(ctx, admissionKey{}, true), timeout)
	release := sync.OnceFunc(func() {
		cancel()
		c.preparationMu.Lock()
		defer c.preparationMu.Unlock()
		c.preparations[slot].tenant = uuid.Nil
		c.preparations[slot].principal = uuid.Nil
	})
	return bounded, release, nil
}

func (c *limiter) claimPreparation(ctx context.Context, gid, uid uuid.UUID) (int, error) {
	c.preparationMu.Lock()
	defer c.preparationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if gid == uuid.Nil || uid == uuid.Nil {
		return -1, ErrBusy
	}
	// Check both scopes before claiming a slot. In-flight work is the only
	// admission state, so tenant and account identifiers never accumulate.
	slot := -1
	for i, preparing := range c.preparations {
		if preparing.tenant == gid || preparing.principal == uid {
			return -1, ErrBusy
		}
		if preparing.tenant == uuid.Nil {
			slot = i
		}
	}
	if slot < 0 {
		return -1, ErrBusy
	}
	c.preparations[slot].tenant = gid
	c.preparations[slot].principal = uid

	return slot, nil
}

// Upload admission and archive restore may have no principal yet. They still
// share the process-wide slots with scoped Garage and receipt jobs.
func admission(ctx context.Context, limits Limits) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	if ctx.Value(admissionKey{}) != nil {
		return ctx, func() {}, nil
	}
	timeout := time.Minute
	if limits == GarageLimits {
		timeout = 40 * time.Second
	}
	return Acquire(ctx, uuid.New(), uuid.New(), timeout)
}
