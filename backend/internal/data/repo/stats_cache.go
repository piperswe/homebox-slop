package repo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"golang.org/x/sync/singleflight"
)

type cachedStats struct {
	result  GroupStatistics
	expires time.Time
}

type statsCache struct {
	mu         sync.Mutex
	generation uint64
	entries    map[uuid.UUID]cachedStats
	flights    singleflight.Group
}

func (c *statsCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	clear(c.entries)
}

// EnableStatsCache installs hooks once during server initialization, before
// sharing the client. Invalidate all collections because bulk and cascade
// operations can affect multiple groups. TTL bounds changes from other servers,
// raw SQL and the passage of time (warranty expiry).
func (r *GroupRepository) EnableStatsCache() {
	c := &statsCache{entries: make(map[uuid.UUID]cachedStats)}
	r.stats = c
	hook := func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			v, err := next.Mutate(ctx, m)
			if err != nil {
				return v, err
			}
			if transactional, ok := m.(interface{ Tx() (*ent.Tx, error) }); ok {
				if tx, txErr := transactional.Tx(); txErr == nil {
					tx.OnCommit(func(next ent.Committer) ent.Committer {
						return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
							err := next.Commit(ctx, tx)
							c.invalidate()
							return err
						})
					})
					return v, nil
				}
			}
			c.invalidate()
			return v, nil
		})
	}
	r.db.Entity.Use(hook)
	r.db.EntityType.Use(hook)
	r.db.Tag.Use(hook)
	r.db.UserGroup.Use(hook)
	r.db.User.Use(hook)
	r.db.Group.Use(hook)
}

// StatsGroup shares one read per collection and generation. A cancelled
// waiter must not cancel the query for other requests.
func (r *GroupRepository) StatsGroup(ctx context.Context, gid uuid.UUID) (GroupStatistics, error) {
	if r.stats == nil {
		return r.loadStats(ctx, gid)
	}
	return r.stats.get(ctx, gid, r.loadStats)
}

func (c *statsCache) get(ctx context.Context, gid uuid.UUID, load func(context.Context, uuid.UUID) (GroupStatistics, error)) (GroupStatistics, error) {
	if err := ctx.Err(); err != nil {
		return GroupStatistics{}, err
	}
	c.mu.Lock()
	generation := c.generation
	entry := c.entries[gid]
	c.mu.Unlock()
	if time.Now().Before(entry.expires) {
		return entry.result, nil
	}
	ch := c.flights.DoChan(fmt.Sprintf("%s/%d", gid, generation), func() (any, error) {
		c.mu.Lock()
		entry := c.entries[gid]
		c.mu.Unlock()
		if time.Now().Before(entry.expires) {
			return entry.result, nil
		}
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		expires := time.Now().Add(5 * time.Second)
		result, err := load(work, gid)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.generation == generation {
			if len(c.entries) >= 128 {
				for old := range c.entries {
					delete(c.entries, old)
					break
				}
			}
			c.entries[gid] = cachedStats{result, expires}
		}
		return result, nil
	})
	select {
	case <-ctx.Done():
		return GroupStatistics{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return GroupStatistics{}, res.Err
		}
		return res.Val.(GroupStatistics), nil
	}
}
