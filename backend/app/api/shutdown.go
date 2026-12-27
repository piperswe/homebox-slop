package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"gocloud.dev/pubsub"
)

// Give every parallel shutdown component the same bounded budget, and leave
// a small margin for the runner to observe completion.
const (
	shutdownBudget          = 10 * time.Second
	shutdownComponentBudget = 8 * time.Second
)

func serveUntilCanceled(ctx context.Context, server *http.Server, serve func() error, budget time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- serve() }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
		defer cancel()
		// Serve returns as soon as Shutdown closes its listeners, but the
		// runner must wait until in-flight requests finish or are terminated.
		if err := server.Shutdown(shutdownCtx); err != nil {
			return errors.Join(err, server.Close())
		}
		select {
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case <-shutdownCtx.Done():
			return errors.Join(shutdownCtx.Err(), server.Close())
		}
	}
}

// Subscription and topic share one fresh cleanup deadline rather than the
// already-cancelled receive context (or two independent full deadlines).
func shutdownPubSub(ctx context.Context, topic *pubsub.Topic, sub *pubsub.Subscription, name string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownComponentBudget)
	defer cancel()
	if sub != nil {
		if err := sub.Shutdown(cleanupCtx); err != nil {
			log.Err(err).Str("topic", name).Msg("failed to shut down pubsub subscription")
		}
	}
	if err := topic.Shutdown(cleanupCtx); err != nil {
		log.Err(err).Str("topic", name).Msg("failed to shut down pubsub topic")
	}
}
