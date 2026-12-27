package search

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meilisearch/meilisearch-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testReindexIndex struct {
	meilisearch.IndexManager
	mu         sync.Mutex
	docs       map[string]meiliDocument
	firstList  atomic.Bool
	listing    chan struct{}
	resumeList chan struct{}
}

func (i *testReindexIndex) AddDocumentsWithContext(_ context.Context, documents any, _ *meilisearch.DocumentOptions) (*meilisearch.TaskInfo, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, doc := range documents.([]meiliDocument) {
		i.docs[doc.ID] = doc
	}
	return &meilisearch.TaskInfo{}, nil
}

func (i *testReindexIndex) GetDocumentsWithContext(ctx context.Context, _ *meilisearch.DocumentsQuery, resp *meilisearch.DocumentsResult) error {
	if i.firstList.CompareAndSwap(false, true) {
		close(i.listing)
		select {
		case <-i.resumeList:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	for id := range i.docs {
		raw, _ := json.Marshal(id)
		resp.Results = append(resp.Results, meilisearch.Hit{"id": raw})
	}
	return nil
}

func (i *testReindexIndex) DeleteDocumentsWithContext(_ context.Context, ids []string, _ *meilisearch.DocumentOptions) (*meilisearch.TaskInfo, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, id := range ids {
		delete(i.docs, id)
	}
	return &meilisearch.TaskInfo{}, nil
}

type testReindexClient struct{ meilisearch.ServiceManager }

func (*testReindexClient) WaitForTaskWithContext(context.Context, int64, time.Duration) (*meilisearch.Task, error) {
	return &meilisearch.Task{Status: meilisearch.TaskStatusSucceeded}, nil
}

func TestMeilisearchOverlappingRebuildsPreserveNewDocuments(t *testing.T) {
	db := newTestEntClient(t)
	ctx := context.Background()
	g := db.Group.Create().SetName("test").SaveX(ctx)
	et := db.EntityType.Create().SetName("Item").SetGroup(g).SaveX(ctx)
	first := db.Entity.Create().SetName("first").SetGroup(g).SetEntityType(et).SaveX(ctx)
	index := &testReindexIndex{
		docs:       map[string]meiliDocument{},
		listing:    make(chan struct{}),
		resumeList: make(chan struct{}),
	}
	var released sync.Once
	release := func() { released.Do(func() { close(index.resumeList) }) }
	defer release()
	engine := &MeilisearchEngine{client: &testReindexClient{}, index: index, db: db}
	oldDone := make(chan error, 1)
	go func() { oldDone <- engine.ReindexAll(ctx) }()
	select {
	case <-index.listing:
	case <-time.After(time.Second):
		t.Fatal("full rebuild never reached pruning")
	}
	second := db.Entity.Create().SetName("second").SetGroup(g).SetEntityType(et).SaveX(ctx)
	// Simulate another process indexing the newly-created DB row before the
	// older full pass prunes its original snapshot.
	index.mu.Lock()
	index.docs[second.ID.String()] = meiliDocument{ID: second.ID.String()}
	index.mu.Unlock()

	// A cancelled group pass must stop waiting, not execute out of order.
	cancelled, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, engine.ReindexGroup(cancelled, g.ID), context.DeadlineExceeded)
	newDone := make(chan error, 1)
	go func() { newDone <- engine.ReindexGroup(ctx, g.ID) }()
	select {
	case err := <-newDone:
		require.NoError(t, err)
		t.Fatal("group rebuild finished while full rebuild was still pruning")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	require.NoError(t, <-oldDone)
	require.NoError(t, <-newDone)
	index.mu.Lock()
	defer index.mu.Unlock()
	assert.Contains(t, index.docs, first.ID.String())
	assert.Contains(t, index.docs, second.ID.String())
	assert.Len(t, index.docs, 2)
}
