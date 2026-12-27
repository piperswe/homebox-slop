package reminders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	inFlightLimit = 10 * time.Minute
	writeTimeout  = 10 * time.Second
)

type DeliveryState string

const (
	Sending   DeliveryState = "sending"
	Delivered DeliveryState = "delivered"
	Retry     DeliveryState = "retry"
	Dormant   DeliveryState = "dormant"
	Uncertain DeliveryState = "uncertain"
)

// Delivery is local worker state. The repository keys it by occurrence, stage
// and destination. No message content or destination credentials live here.
type Delivery struct {
	State     DeliveryState
	Token     uuid.UUID
	Attempts  int
	NextAt    time.Time
	UpdatedAt time.Time
}

// Start selects the sources to send and returns their durable claims. The
// repository must load the current notice and persist every returned change
// in one serialized transaction before submitting anything to the notifier.
// An interrupted Sending row can have reached the destination, so expiry
// records uncertainty and never starts another send for that key.
func Start(notice Notice, existing map[Key]Delivery, now time.Time) (Notice, map[Key]Delivery, uuid.UUID) {
	next := make(map[Key]Delivery)
	wait := false
	for _, source := range notice.Sources {
		row := existing[source.Key]
		switch row.State {
		case Sending:
			if now.Before(row.NextAt) {
				wait = true
				continue
			}
			row.State, row.NextAt, row.UpdatedAt = Uncertain, time.Time{}, now
			next[source.Key] = row
		case Retry:
			wait = wait || now.Before(row.NextAt)
		case Delivered, Dormant, Uncertain:
		}
	}
	out := Notice{Selector: notice.Selector}
	if wait {
		return out, next, uuid.Nil
	}
	token := uuid.New()
	for _, source := range notice.Sources {
		row := existing[source.Key]
		if row.State != "" && row.State != Retry && row.State != Dormant {
			continue
		}
		next[source.Key] = Delivery{
			State: Sending, Token: token, Attempts: row.Attempts + 1,
			NextAt: now.Add(inFlightLimit), UpdatedAt: now,
		}
		out.Sources = append(out.Sources, source)
	}
	if len(out.Sources) == 0 {
		return out, next, uuid.Nil
	}
	return out, next, token
}

type Result int

const (
	// Unknown is also the default for a sender that cannot confirm the result.
	Unknown Result = iota
	Accepted
	Rejected
	Suppressed
)

// Finish permits only the original sender to change its claim. It can record a
// definitive late response even after another worker marked the row uncertain.
func Finish(row Delivery, token uuid.UUID, result Result, now time.Time) (Delivery, bool) {
	if token == uuid.Nil || row.Token != token || (row.State != Sending && row.State != Uncertain) {
		return Delivery{}, false
	}
	row.UpdatedAt, row.NextAt, row.Token = now, time.Time{}, uuid.Nil
	switch result {
	case Accepted:
		row.State = Delivered
	case Suppressed:
		row.State = Dormant
		row.Attempts = max(0, row.Attempts-1)
	case Rejected:
		row.State = Retry
		// One minute, doubling to at most one hour. A definitive failure
		// is only retried while its source remains eligible.
		delay := time.Minute << min(max(row.Attempts-1, 0), 6)
		row.NextAt = now.Add(min(delay, time.Hour))
	default:
		row.State = Uncertain
	}
	return row, true
}

type Scope struct {
	GroupID       uuid.UUID
	ItemID        uuid.UUID
	DestinationID uuid.UUID
}

type Dispatch struct {
	Notice
	Scope    Scope
	Token    uuid.UUID
	ItemName string
	URL      string
}

type Store interface {
	// Claim rechecks the current item, settings, destination and notice in the
	// same transaction as the claim. A zero token means there is nothing to send.
	Claim(context.Context, Scope, Selector, time.Time) (Dispatch, error)
	// Resolve records the outcome of all claimed sources atomically.
	Resolve(context.Context, Scope, Dispatch, Result, time.Time) error
}

type Engine struct {
	Store Store
	Now   func() time.Time
	Send  func(context.Context, Dispatch) Result
}

// Deliver isolates failures by destination and notice. Selectors and
// destinations are discovered by the caller without holding a write lock.
func (e Engine) Deliver(ctx context.Context, groupID, itemID uuid.UUID, notices []Notice, destinations []uuid.UUID) error {
	var failures []error
	for _, destination := range destinations {
		scope := Scope{GroupID: groupID, ItemID: itemID, DestinationID: destination}
		for _, notice := range notices {
			if err := ctx.Err(); err != nil {
				return errors.Join(append(failures, err)...)
			}
			if err := e.deliver(ctx, scope, notice.Selector); err != nil {
				failures = append(failures, fmt.Errorf("garage reminder destination %s: %w", destination, err))
			}
		}
	}
	return errors.Join(failures...)
}

func (e Engine) deliver(ctx context.Context, scope Scope, selector Selector) error {
	dispatch, err := e.Store.Claim(ctx, scope, selector, e.Now())
	if err != nil || dispatch.Token == uuid.Nil {
		return err
	}
	result := e.Send(ctx, dispatch)
	// If shutdown canceled the request, still try to finish recording its
	// outcome. A failed acknowledgment leaves the durable claim in place.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	resolveErr := e.Store.Resolve(writeCtx, scope, dispatch, result, e.Now())
	switch result {
	case Accepted, Suppressed:
		return resolveErr
	case Rejected:
		return errors.Join(errors.New("notification failed and will retry"), resolveErr)
	default:
		return errors.Join(errors.New("notification outcome is uncertain"), resolveErr)
	}
}
