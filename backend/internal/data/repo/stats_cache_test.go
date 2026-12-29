package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestStatsInvalidationDuringLoad(t *testing.T) {
	cache := &statsCache{entries: make(map[uuid.UUID]cachedStats)}
	gid := uuid.New()
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = cache.get(t.Context(), gid, func(context.Context, uuid.UUID) (GroupStatistics, error) {
			close(started)
			<-release
			return GroupStatistics{TotalItems: 1}, nil
		})
	}()
	<-started
	cache.invalidate()
	calls := 0
	load := func(context.Context, uuid.UUID) (GroupStatistics, error) {
		calls++
		return GroupStatistics{TotalItems: 2}, nil
	}
	got, err := cache.get(t.Context(), gid, load)
	close(release)
	<-done
	require.NoError(t, err)
	require.Equal(t, 2, got.TotalItems)
	got, err = cache.get(t.Context(), gid, load)
	require.NoError(t, err)
	require.Equal(t, 2, got.TotalItems)
	require.Equal(t, 1, calls)
}
