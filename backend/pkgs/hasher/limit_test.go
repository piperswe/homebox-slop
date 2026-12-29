package hasher

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestPasswordWorkBounded(t *testing.T) {
	if !enabled {
		t.Skip("hashing disabled")
	}
	for range cap(passwordSlots) {
		if err := acquirePasswordSlot(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(releasePasswordSlot)
	}
	dummy, stop := context.WithCancel(t.Context())
	waiting := make(chan struct{})
	observed := &waitingContext{Context: dummy, notify: sync.OnceFunc(func() { close(waiting) })}
	done := make(chan struct{})
	go func() {
		CheckDummyPasswordHashCtx(observed)
		close(done)
	}()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		stop()
		t.Fatal("dummy check never reached the queue")
	}
	stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled dummy check blocked")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := HashPasswordCtx(ctx, "test"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for KDF slot: %v", err)
	}
	if ok, upgrade := CheckPasswordHashCtx(ctx, "test", staticDummyHash); ok || upgrade {
		t.Fatal("cancelled verification accepted")
	}
}

type waitingContext struct {
	context.Context
	notify func()
}

func (c *waitingContext) Done() <-chan struct{} { c.notify(); return c.Context.Done() }
