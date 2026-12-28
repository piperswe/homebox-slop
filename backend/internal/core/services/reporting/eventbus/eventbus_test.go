package eventbus

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSlowSubscriberDoesNotBlockPublishOrDropInvalidations(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bus := New()
	first, second := GroupMutationEvent{GID: uuid.New()}, GroupMutationEvent{GID: uuid.New()}
	wake := make(chan struct{})
	var released sync.Once
	release := func() { released.Do(func() { close(wake) }) }
	defer release()
	received := make(chan eventData, 4)
	var once sync.Once
	bus.Subscribe(EventEntityMutation, func(data any) {
		event := data.(GroupMutationEvent)
		received <- eventData{event: EventEntityMutation, data: event}
		once.Do(func() { <-wake })
	})
	bus.Subscribe(EventTagMutation, func(data any) {
		received <- eventData{event: EventTagMutation, data: data.(GroupMutationEvent)}
	})
	bus.Subscribe(EventAttachmentMutation, func(data any) {
		received <- eventData{event: EventAttachmentMutation, data: data.(GroupMutationEvent)}
	})
	done := make(chan error, 1)
	go func() { done <- bus.Run(ctx) }()
	bus.Publish(EventEntityMutation, first)
	get := func() eventData {
		t.Helper()
		select {
		case event := <-received:
			return event
		case <-time.After(time.Second):
			t.Fatal("expected pending invalidation")
			return eventData{}
		}
	}
	assert.Equal(t, eventData{event: EventEntityMutation, data: first}, get())

	published := make(chan struct{})
	go func() {
		for range 500 {
			bus.Publish(EventEntityMutation, first)
			bus.Publish(EventEntityMutation, second)
			bus.Publish(EventTagMutation, first)
			bus.Publish(EventAttachmentMutation, second)
		}
		close(published)
	}()
	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("publisher stalled behind the subscriber")
	}
	// The invalidation published while the first callback was running is not
	// lost. Repeated invalidations are coalesced, preserving groups and order.
	release()
	assert.Equal(t, eventData{event: EventEntityMutation, data: first}, get())
	assert.Equal(t, eventData{event: EventEntityMutation, data: second}, get())
	assert.Equal(t, eventData{event: EventTagMutation, data: first}, get())
	assert.Equal(t, eventData{event: EventAttachmentMutation, data: second}, get())
	cancel()
	require.NoError(t, <-done)
	// Publishing after shutdown cannot fill a stale bus queue.
	bus.Publish(EventEntityMutation, first)
}
