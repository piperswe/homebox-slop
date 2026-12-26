package reminders

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

type deliveryStub struct {
	mu       sync.Mutex
	rows     map[Scope]map[Key]Delivery
	current  map[Scope][]Notice
	writeErr error
}

func (s *deliveryStub) Claim(_ context.Context, scope Scope, selector Selector, now time.Time) (Dispatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, notice := range s.current[scope] {
		if notice.Selector != selector {
			continue
		}
		if s.rows[scope] == nil {
			s.rows[scope] = make(map[Key]Delivery)
		}
		selected, updates, token := Start(notice, s.rows[scope], now)
		for key, delivery := range updates {
			s.rows[scope][key] = delivery
		}
		return Dispatch{Notice: selected, Token: token}, nil
	}
	return Dispatch{}, nil
}

func (s *deliveryStub) Resolve(_ context.Context, scope Scope, dispatch Dispatch, result Result, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeErr != nil {
		return s.writeErr
	}
	for _, source := range dispatch.Sources {
		row, ok := Finish(s.rows[scope][source.Key], dispatch.Token, result, now)
		if ok {
			s.rows[scope][source.Key] = row
		}
	}
	return nil
}

func TestDeliveryRetryIsolatedAcrossDestinationsAndRestarts(t *testing.T) {
	t.Parallel()
	group, item, unreliable, working := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	one, two := Scope{group, item, unreliable}, Scope{group, item, working}
	before := time.Date(2027, time.February, 3, 0, 0, 0, 0, time.UTC)
	now := before
	day := now.Format(time.DateOnly)
	target := garage.ServiceTarget{Operation: "oil", Effect: replaceEffect}
	booking := Booking{ID: uuid.New(), Name: "Oil service", Day: day, Targets: []Work{{Target: target}}}
	planned := Notices(day, []garage.ServicePlanProgress{dueStatus(target), dueStatus(target)}, []Booking{booking})
	store := &deliveryStub{rows: make(map[Scope]map[Key]Delivery), current: map[Scope][]Notice{one: planned, two: planned}}
	attempts := map[uuid.UUID]int{}
	send := func(_ context.Context, dispatch Dispatch) Result {
		require.Len(t, dispatch.Sources, 3)
		for _, scope := range []Scope{one, two} {
			if store.rows[scope][dispatch.Sources[0].Key].Token == dispatch.Token {
				attempts[scope.DestinationID]++
				if scope == one && attempts[scope.DestinationID] == 1 {
					return Rejected
				}
				return Accepted
			}
		}
		t.Fatal("notifier was invoked without a durable claim")
		return Unknown
	}
	restart := func() error {
		worker := Engine{Store: store, Now: func() time.Time { return now }, Send: send}
		return worker.Deliver(t.Context(), group, item, planned, []uuid.UUID{unreliable, working})
	}
	require.ErrorContains(t, restart(), "notification failed and will retry")
	require.NoError(t, restart())
	now = before.Add(time.Minute)
	require.NoError(t, restart())
	require.NoError(t, restart())
	require.Equal(t, map[uuid.UUID]int{unreliable: 2, working: 1}, attempts)
}

func TestDeliveryRechecksCurrentEligibilityAndContent(t *testing.T) {
	t.Parallel()
	scope := Scope{uuid.New(), uuid.New(), uuid.New()}
	now := time.Date(2027, time.February, 3, 0, 0, 0, 0, time.UTC)
	day := now.Format(time.DateOnly)
	target := garage.ServiceTarget{Operation: "oil", Effect: replaceEffect}
	first, second := dueStatus(target), dueStatus(target)
	planned := Notices(day, []garage.ServicePlanProgress{first, second}, nil)
	cases := []struct {
		name    string
		current []Notice
	}{
		{"sold", nil},
		{"archived", nil},
		{"restore is paused", nil},
		{"destination disabled", nil},
		{"partially performed", Notices(day, []garage.ServicePlanProgress{second}, nil)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			sent := 0
			store := &deliveryStub{rows: make(map[Scope]map[Key]Delivery), current: map[Scope][]Notice{scope: tt.current}}
			worker := Engine{Store: store, Now: func() time.Time { return now }, Send: func(_ context.Context, dispatch Dispatch) Result {
				require.Len(t, dispatch.Sources, 1)
				require.Equal(t, second.Occurrence, dispatch.Sources[0].Occurrence)
				sent++
				return Accepted
			}}
			require.NoError(t, worker.Deliver(t.Context(), scope.GroupID, scope.ItemID, planned, []uuid.UUID{scope.DestinationID}))
			require.Equal(t, len(tt.current), sent)
		})
	}
}

func TestConcurrentDeliveryKeepsClaimAfterAcknowledgmentFailure(t *testing.T) {
	t.Parallel()
	scope := Scope{uuid.New(), uuid.New(), uuid.New()}
	now := time.Date(2027, time.February, 3, 0, 0, 0, 0, time.UTC)
	planned := Notices(now.Format(time.DateOnly), []garage.ServicePlanProgress{dueStatus(garage.ServiceTarget{Operation: "oil", Effect: replaceEffect})}, nil)
	store := &deliveryStub{rows: make(map[Scope]map[Key]Delivery), current: map[Scope][]Notice{scope: planned}}
	store.writeErr = errors.New("database unavailable after submission")
	started, release := make(chan struct{}, 1), make(chan struct{})
	worker := Engine{Store: store, Now: func() time.Time { return now }, Send: func(ctx context.Context, _ Dispatch) Result {
		select {
		case started <- struct{}{}:
		default:
			t.Error("a delivery was repeated")
			return Unknown
		}
		select {
		case <-release:
		case <-ctx.Done():
			t.Error("notifier did not finish")
		}
		return Accepted
	}}
	deliver := func() error {
		return worker.Deliver(t.Context(), scope.GroupID, scope.ItemID, planned, []uuid.UUID{scope.DestinationID})
	}
	done := make(chan error, 1)
	go func() { done <- deliver() }()
	<-started
	require.NoError(t, deliver())
	close(release)
	require.ErrorIs(t, <-done, store.writeErr)
	now = now.Add(inFlightLimit)
	store.writeErr = nil
	require.NoError(t, deliver())
	require.NoError(t, deliver())
	require.Empty(t, started)
	require.Equal(t, Uncertain, store.rows[scope][planned[0].Sources[0].Key].State)
}
