// Package eventbus provides an interface for event bus.
package eventbus

import (
	"context"
	"slices"
	"sync"

	"github.com/google/uuid"
)

type Event string

const (
	EventTagMutation        Event = "tags.mutation"
	EventEntityMutation     Event = "entity.mutation"
	EventAttachmentMutation Event = "attachment.mutation"
	EventUserMutation       Event = "user.mutation"
	EventExportMutation     Event = "export.mutation"
	EventImportMutation     Event = "import.mutation"

	EventLabelTemplateMutation Event = "label_template.mutation"
)

type GroupMutationEvent struct {
	GID uuid.UUID
}

// Events are collection invalidations, not individual mutation records. Multiple
// pending invalidations for the same collection and event have identical meaning.
type eventData struct {
	event Event
	data  GroupMutationEvent
}

type EventBus struct {
	mu          sync.Mutex
	started     bool
	stopped     bool
	wake        chan struct{}
	pending     map[eventData]struct{}
	queue       []eventData
	subscribers map[Event][]func(any)
}

func New() *EventBus {
	return &EventBus{
		wake:    make(chan struct{}, 1),
		pending: make(map[eventData]struct{}),
		subscribers: map[Event][]func(any){
			EventTagMutation:        {},
			EventEntityMutation:     {},
			EventAttachmentMutation: {},
			EventUserMutation:       {},
			EventExportMutation:     {},
			EventImportMutation:     {},

			EventLabelTemplateMutation: {},
		},
	}
}

func (e *EventBus) Run(ctx context.Context) error {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		panic("event bus already started")
	}
	e.started = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.stopped = true
		e.queue = nil
		clear(e.pending)
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-e.wake:
			for ctx.Err() == nil {
				event, callbacks, ok := e.pop()
				if !ok {
					break
				}
				for _, fn := range callbacks {
					fn(event.data)
				}
			}
		}
	}
}

func (e *EventBus) pop() (eventData, []func(any), bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.queue) == 0 {
		return eventData{}, nil, false
	}
	event := e.queue[0]
	e.queue[0] = eventData{}
	e.queue = e.queue[1:]
	if len(e.queue) == 0 {
		e.queue = nil
	}
	// Remove before invoking callbacks so an invalidation published while
	// one is in flight gets its own future delivery.
	delete(e.pending, event)
	return event, slices.Clone(e.subscribers[event.event]), true
}

// Publish is independent of the subscriber's progress. Coalescing identical
// pending invalidations bounds memory by the number of collections and event
// types affected, rather than the number of inventory mutations.
func (e *EventBus) Publish(event Event, data GroupMutationEvent) {
	entry := eventData{event: event, data: data}
	e.mu.Lock()
	if _, known := e.subscribers[event]; !known || e.stopped {
		e.mu.Unlock()
		return
	}
	if _, exists := e.pending[entry]; !exists {
		e.pending[entry] = struct{}{}
		e.queue = append(e.queue, entry)
	}
	e.mu.Unlock()

	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *EventBus) Subscribe(event Event, fn func(any)) {
	e.mu.Lock()
	defer e.mu.Unlock()

	arr, ok := e.subscribers[event]
	if !ok {
		panic("event not found")
	}

	e.subscribers[event] = append(arr, fn)
}
