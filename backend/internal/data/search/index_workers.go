package search

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data"
)

// RunIndexJobs runs a bounded number of jobs while consuming their results
// serially. A consumer that returns false stops new work and discards the
// results of started jobs. The caller's context controls cancellation of work already in flight.
func RunIndexJobs[T any](ctx context.Context, concurrency, count int, work func(int) T, consume func(T) bool) {
	runIndexJobs(ctx, concurrency, count, work, consume, false)
}

// DrainIndexJobs is RunIndexJobs for work that is paid for: after the
// consumer stops new work, it still receives the results of jobs that had
// already started, so a finished one is kept and a later error is seen.
func DrainIndexJobs[T any](ctx context.Context, concurrency, count int, work func(int) T, consume func(T) bool) {
	runIndexJobs(ctx, concurrency, count, work, consume, true)
}

func runIndexJobs[T any](ctx context.Context, concurrency, count int, work func(int) T, consume func(T) bool, drain bool) {
	if count == 0 {
		return
	}
	if concurrency <= 1 || count == 1 {
		for i := 0; i < count && ctx.Err() == nil; i++ {
			if !consume(work(i)) {
				return
			}
		}
		return
	}
	jobs := make(chan int)
	results := make(chan T)
	dispatch, stop := context.WithCancel(ctx)
	defer stop()
	var workers sync.WaitGroup
	for range min(count, concurrency) {
		workers.Go(func() {
			for i := range jobs {
				if dispatch.Err() != nil {
					return
				}
				results <- work(i)
			}
		})
	}
	go func() {
		for i := range count {
			select {
			case jobs <- i:
			case <-dispatch.Done():
				close(jobs)
				workers.Wait()
				close(results)
				return
			}
		}
		close(jobs)
		workers.Wait()
		close(results)
	}()
	stopped := false
	for result := range results {
		if stopped && !drain {
			continue
		}
		if !consume(result) && !stopped {
			stopped = true
			stop()
		}
	}
}

func (e *EmbeddingEngine) PhotoIndexConcurrency(local bool) int {
	if local {
		return min(e.indexConcurrency, 4, runtime.GOMAXPROCS(0))
	}
	return e.indexConcurrency
}

func (e *EmbeddingEngine) writeIndex(ctx context.Context, write func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case e.indexWrites <- struct{}{}:
		defer func() { <-e.indexWrites }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for _, wait := range []time.Duration{20 * time.Millisecond, 40 * time.Millisecond} {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := write()
		if !data.IsContention(err) {
			return err
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return write()
}
