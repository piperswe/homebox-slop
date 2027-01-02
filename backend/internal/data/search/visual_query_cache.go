package search

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"sync"
)

const maxVisualQueryFlights = 64

type visualQueryFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	vector  []float32
	err     error
}

// Each immutable engine owns its provider/config namespace. Keys additionally
// include the collection and exact outgoing text; only hashes/vectors persist.
type visualQueryCache struct {
	mu      sync.Mutex
	cache   *queryLRUCache
	flights map[[32]byte]*visualQueryFlight
}

func (e *EmbeddingEngine) cachedVisualQuery(ctx context.Context, namespace, text string, build func(context.Context, string) ([]float32, error)) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(namespace + "\x00" + text))
	c := &e.visualQueries
	c.mu.Lock()
	if c.cache == nil {
		c.cache = newQueryLRUCache(embeddingQueryCache)
		c.flights = make(map[[32]byte]*visualQueryFlight)
	}
	if vector, ok := c.cache.get(string(key[:])); ok {
		c.mu.Unlock()
		return slices.Clone(vector), nil
	}
	flight := c.flights[key]
	if flight == nil {
		if len(c.flights) >= maxVisualQueryFlights {
			c.mu.Unlock()
			return nil, fmt.Errorf("visual query cache busy")
		}
		// Preserve inference/managed authorization values while allowing each
		// waiter to cancel independently. The last departing waiter cancels work.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.queryTimeout)
		flight = &visualQueryFlight{done: make(chan struct{}), cancel: cancel}
		c.flights[key] = flight
		go func() {
			stop := context.AfterFunc(e.ctx, cancel)
			defer stop()
			defer cancel()
			vector, err := build(work, text)
			if err == nil {
				err = work.Err()
			}
			if err == nil && (len(vector) == 0 || len(vector) > maxGroundedVectorBytes/4) {
				err = fmt.Errorf("invalid visual query vector size")
			}
			if err == nil {
				for _, value := range vector {
					if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
						err = fmt.Errorf("invalid visual query vector value")
						break
					}
				}
			}
			if err != nil {
				vector = nil
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			flight.vector, flight.err = slices.Clone(vector), err
			if c.flights[key] == flight {
				delete(c.flights, key)
				if err == nil {
					c.cache.put(string(key[:]), flight.vector)
				}
			}
			close(flight.done)
		}()
	}
	flight.waiters++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		flight.waiters--
		if flight.waiters == 0 {
			flight.cancel()
			if c.flights[key] == flight {
				delete(c.flights, key)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-flight.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return slices.Clone(flight.vector), flight.err
	}
}
