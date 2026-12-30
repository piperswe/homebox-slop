package services

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

// EnrichSender delivers to a freshly resolved destination.
type EnrichSender func(ctx context.Context, rawURL, message string) error

// DeliverOne claims a pending or abandoned delivery. A crash after sending
// but before recording success can result in a second delivery after 15 minutes.
func (s *EnrichService) DeliverOne(ctx context.Context, now time.Time) (bool, error) {
	store := s.repos.Enrich
	claim, ok, err := store.ClaimNotification(ctx, now)
	if !ok || err != nil {
		return false, err
	}
	b, err := store.Batch(ctx, claim.GroupID, claim.BatchID)
	if err != nil {
		return true, err
	}
	dest, err := s.repos.Notifiers.GetActiveDestination(ctx, claim.GroupID, claim.NotifierID)
	if ent.IsNotFound(err) {
		return true, store.FinishNotification(ctx, claim, "skipped", now)
	}
	if err != nil {
		return true, err
	}
	message := fmt.Sprintf("Enrichment finished: %d items. %d verified, %d waiting on you, %d need attention. /enrichment/%s", b.Total, b.Counts["done"], b.Counts["waiting"], b.Counts["failed"], b.ID)
	state := "sent"
	if s.send == nil || s.send(ctx, dest.URL, message) != nil {
		state = "failed"
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	return true, store.FinishNotification(ctx, claim, state, now)
}

// RunNotifications drains the durable per-destination queue until shutdown.
func (s *EnrichService) RunNotifications(ctx context.Context) error {
	for ctx.Err() == nil {
		ok, err := s.DeliverOne(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			log.Error().Err(err).Msg("record enrichment notification")
		}
		if !ok || err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
		}
	}
	return nil
}
