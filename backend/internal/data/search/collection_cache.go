package search

import (
	"container/list"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"golang.org/x/sync/singleflight"
)

const (
	collectionCacheEntries = 16
	collectionCacheBytes   = 64 << 20
	collectionLoadTimeout  = 30 * time.Second
)

// collectionSnapshot is immutable after publication. It contains no query or
// feature-specific projections: managed grants are applied on every request.
type collectionSnapshot struct {
	rows     []*ent.Entity
	docs     map[uuid.UUID]experimentalDoc
	revision int64
	bytes    int
}

type collectionCacheEntry struct {
	group uuid.UUID
	data  *collectionSnapshot
}

type collectionCache struct {
	mu      sync.Mutex
	entries map[uuid.UUID]*list.Element
	lru     list.List
	bytes   int
	flights singleflight.Group
}

func (c *collectionCache) get(gid uuid.UUID, revision int64) *collectionSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry := c.entries[gid]; entry != nil {
		data := entry.Value.(collectionCacheEntry).data
		if data.revision == revision {
			c.lru.MoveToFront(entry)
			return data
		}
	}
	return nil
}

func (c *collectionCache) put(gid uuid.UUID, data *collectionSnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry := c.entries[gid]; entry != nil {
		old := entry.Value.(collectionCacheEntry).data
		if old.revision > data.revision {
			return // An older concurrent fill must not replace newer data.
		}
		c.bytes -= old.bytes
		c.lru.Remove(entry)
		delete(c.entries, gid)
	}
	if data.bytes > collectionCacheBytes {
		return
	}
	if c.entries == nil {
		c.entries = make(map[uuid.UUID]*list.Element)
	}
	for c.lru.Len() >= collectionCacheEntries || c.bytes+data.bytes > collectionCacheBytes {
		old := c.lru.Back()
		entry := old.Value.(collectionCacheEntry)
		c.bytes -= entry.data.bytes
		delete(c.entries, entry.group)
		c.lru.Remove(old)
	}
	c.entries[gid] = c.lru.PushFront(collectionCacheEntry{gid, data})
	c.bytes += data.bytes
}

func (e *EmbeddingEngine) collectionRevision(ctx context.Context, gid uuid.UUID) (int64, error) {
	var revision int64
	err := e.db.Sql().QueryRowContext(ctx, "SELECT revision FROM search_revisions WHERE group_id=$1", gid).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}

func (e *EmbeddingEngine) loadCollection(ctx context.Context, gid uuid.UUID) (*collectionSnapshot, error) {
	if e.db.IsTx() {
		// Never put uncommitted rows into a process-wide snapshot, or read a
		// revision through a different connection than the transaction.
		return e.readCollection(ctx, gid)
	}
	revision, err := e.collectionRevision(ctx, gid)
	if err != nil {
		return nil, err
	}
	if data := e.collections.get(gid, revision); data != nil {
		return data, ctx.Err()
	}
	key := fmt.Sprintf("%s/%d", gid, revision)
	result := e.collections.flights.DoChan(key, func() (any, error) {
		// A canceled waiter must not interrupt another request's preparation.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), collectionLoadTimeout)
		stop := context.AfterFunc(e.ctx, cancel)
		defer stop()
		defer cancel()
		for range 3 {
			before, err := e.collectionRevision(work, gid)
			if err != nil {
				return nil, err
			}
			if data := e.collections.get(gid, before); data != nil {
				return data, nil
			}
			data, err := e.readCollection(work, gid)
			if err != nil {
				return nil, err
			}
			after, err := e.collectionRevision(work, gid)
			if err != nil {
				return nil, err
			}
			if before != after {
				continue // Discard a load that straddled a committed mutation.
			}
			data.revision = after
			data.bytes = snapshotSize(reflect.ValueOf(data.rows))
			for _, doc := range data.docs {
				data.bytes += 128 + len(doc.identity) + len(doc.detail) + len(doc.lexicalIdentity) + len(doc.lexicalDetail)
			}
			e.collections.put(gid, data)
			return data, nil
		}
		return nil, errors.New("collection changed during search preparation; retry the search")
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-result:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*collectionSnapshot), ctx.Err()
	}
}

func (e *EmbeddingEngine) readCollection(ctx context.Context, gid uuid.UUID) (*collectionSnapshot, error) {
	rows, err := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).WithFields().WithTag().WithEntityType().WithParent().WithLocation().All(ctx)
	if err != nil {
		return nil, err
	}
	docs, err := e.experimentalDocs(ctx, gid, rows)
	if err != nil {
		return nil, err
	}
	return &collectionSnapshot{rows: rows, docs: docs}, nil
}

// snapshotSize conservatively counts retained exported payloads, including
// folded byte slices and eager-loaded edges. Those edges are acyclic here.
// Double-counting shared strings/edges is intentional; stop at the cache bound.
func snapshotSize(v reflect.Value) int {
	n := int(v.Type().Size())
	switch v.Kind() {
	case reflect.String:
		n += v.Len()
	case reflect.Pointer:
		if !v.IsNil() {
			n += snapshotSize(v.Elem())
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return n + v.Cap()
		}
		for i := 0; i < v.Len() && n <= collectionCacheBytes; i++ {
			n += snapshotSize(v.Index(i))
		}
	case reflect.Struct:
		for i := 0; i < v.NumField() && n <= collectionCacheBytes; i++ {
			if v.Type().Field(i).IsExported() {
				n += snapshotSize(v.Field(i))
			}
		}
	default:
		// Fixed-size values have no additional retained payload.
	}
	return n
}
