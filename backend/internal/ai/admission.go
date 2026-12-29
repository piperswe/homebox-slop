package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

const maxBackgroundWaiters = 128

var errAdmission = fmt.Errorf("local inference admission: %w", ErrCapacity)

// Broadcast across pools because every release also frees a global slot.
// The caller holds mu when subscribing or notifying.
func (rt *Runtime) notifyAdmission() {
	if rt.changed != nil {
		close(rt.changed)
		rt.changed = nil
	}
}

// Only take a token once a slot is available. Keep one token available
// for foreground calls even when background work can saturate the rate.
func (rt *Runtime) attemptDelay(background bool) time.Duration {
	need := 1.0
	if background && rt.attempts.Burst() > 1 {
		need++
	}
	missing := need - rt.attempts.Tokens()
	if (need == 1 || missing <= 0) && rt.attempts.Allow() {
		return 0
	}
	if limit := rt.attempts.Limit(); limit > 0 {
		return max(time.Millisecond, time.Duration(missing/float64(limit)*float64(time.Second)))
	}
	return time.Second
}

func (r route) acquire(ctx context.Context) (string, func(), error) {
	release, err := r.admit(ctx, false)
	if err != nil {
		return "", nil, err
	}
	key, err := r.credential(ctx)
	if err != nil {
		release()
		return "", nil, err
	}
	return key, release, nil
}

// waitInteractive holds the single interactive waiter's place until it
// wakes. It is called with mu held and releases it only while sleeping.
func (rt *Runtime) waitInteractive(ctx context.Context, name string) {
	p := rt.pools[name]
	if p == nil || p.background != 1 || p.total != 1 || p.waiting != nil {
		return
	}
	wait := make(chan struct{}, 1)
	p.waiting = wait
	rt.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-wait:
	}
	rt.mu.Lock()
	p.waiting = nil
	if p.total == 0 {
		delete(rt.pools, name)
	}
	rt.notifyAdmission()
}

// tryAdmission checks slots and tokens together under mu. A positive delay
// means to wait for a release or refill, whichever comes first.
func (r route) tryAdmission(name string, background, retry bool) (func(), time.Duration) {
	rt := r.runtime
	if retry {
		return nil, rt.attemptDelay(background)
	}
	capacity, global := r.connection.Concurrency, providerSlots
	if background {
		capacity = max(1, capacity-1)
		global--
	}
	p := rt.pools[name]
	if rt.activeRequests >= global || p != nil && (p.total >= capacity || p.waiting != nil) {
		return nil, time.Second
	}
	if delay := rt.attemptDelay(background); delay > 0 {
		return nil, delay
	}
	if p == nil {
		p = &pool{}
		rt.pools[name] = p
	}
	rt.activeRequests++
	p.total++
	if background {
		p.background++
	}
	return func() { rt.releaseSlot(name, p, background) }, 0
}

// Retries already own a slot and wait only for a token, within the
// original connection timeout. Initial calls use the caller's deadline.
func (r route) admit(ctx context.Context, retry bool) (func(), error) {
	rt := r.runtime
	name := r.scope.Group.String() + "/" + r.connection.ID + "/" + r.target.ID
	background := embed.BackgroundInference(ctx)
	var nextCheck time.Time
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !nextCheck.IsZero() && !time.Now().Before(nextCheck) {
			if err := r.check(ctx); err != nil {
				return nil, err
			}
			nextCheck = time.Now().Add(time.Second)
		}
		rt.mu.Lock()
		if !retry && !background && r.connection.Concurrency == 1 {
			rt.waitInteractive(ctx, name)
		}
		if err := ctx.Err(); err != nil {
			rt.mu.Unlock()
			return nil, err
		}
		release, delay := r.tryAdmission(name, background, retry)
		if delay == 0 {
			rt.mu.Unlock()
			return release, nil
		}
		first := nextCheck.IsZero()
		if !background || first && rt.queued >= maxBackgroundWaiters {
			rt.mu.Unlock()
			return nil, errAdmission
		}
		if first {
			rt.queued++
		}
		if rt.changed == nil {
			rt.changed = make(chan struct{})
		}
		changed := rt.changed
		rt.mu.Unlock()

		if first {
			nextCheck = time.Now().Add(time.Second)
			defer func() {
				rt.mu.Lock()
				rt.queued--
				rt.mu.Unlock()
				embed.SignalInferenceWait(ctx, nil)
			}()
			embed.SignalInferenceWait(ctx, errAdmission)
		}
		timer := time.NewTimer(min(delay, time.Until(nextCheck)))
		select {
		case <-ctx.Done():
		case <-changed:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (rt *Runtime) releaseSlot(name string, p *pool, background bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.activeRequests--
	p.total--
	if background {
		p.background--
	}
	if p.waiting != nil {
		select {
		case p.waiting <- struct{}{}:
		default:
		}
	} else if p.total == 0 {
		delete(rt.pools, name)
	}
	rt.notifyAdmission()
}
