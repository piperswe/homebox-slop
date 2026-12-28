package main

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMCPToolRateLimiterEvictsIdleBuckets(t *testing.T) {
	limiter := newMCPToolRateLimiter(120, 30)
	now := time.Unix(1000000, 0)
	for i := range 10000 {
		_, allowed := limiter.allow("fixture:"+strconv.Itoa(i), now)
		require.True(t, allowed)
	}
	_, allowed := limiter.allow("new fixture", now.Add(24*time.Hour))
	require.True(t, allowed)
	require.Equal(t, 1, len(limiter.buckets))
}

func TestMCPToolRateLimiterPreservesPartlyRefilledBucket(t *testing.T) {
	limiter := newMCPToolRateLimiter(1, 1000)
	now := time.Unix(1000000, 0)
	for range 1000 {
		_, allowed := limiter.allow("slow fixture", now)
		require.True(t, allowed)
	}
	after := now.Add(10 * time.Minute)
	_, allowed := limiter.allow("sweep fixture", after)
	require.True(t, allowed)
	require.Equal(t, 2, len(limiter.buckets))
	for range 10 {
		_, allowed := limiter.allow("slow fixture", after)
		require.True(t, allowed)
	}
	retry, allowed := limiter.allow("slow fixture", after)
	require.False(t, allowed)
	require.Equal(t, time.Minute, retry)
}

func TestMCPToolRateLimiterCapacityDoesNotResetActiveBuckets(t *testing.T) {
	limiter := newMCPToolRateLimiter(60, 2)
	now := time.Unix(1000000, 0)
	for i := range maxMCPToolBuckets {
		_, allowed := limiter.allow("fixture:"+strconv.Itoa(i), now)
		require.True(t, allowed)
	}
	retry, allowed := limiter.allow("extra fixture", now)
	require.False(t, allowed)
	require.Positive(t, retry)
	require.LessOrEqual(t, retry, mcpToolBucketSweepInterval)
	var group sync.WaitGroup
	var extraAllowed atomic.Int32
	for i := range 100 {
		group.Go(func() {
			if _, ok := limiter.allow("additional fixture:"+strconv.Itoa(i), now); ok {
				extraAllowed.Add(1)
			}
		})
	}
	group.Wait()
	require.Zero(t, extraAllowed.Load())
	require.Equal(t, maxMCPToolBuckets, len(limiter.buckets))
	_, allowed = limiter.allow("fixture:0", now)
	require.True(t, allowed)
	retry, allowed = limiter.allow("fixture:0", now)
	require.False(t, allowed)
	require.Equal(t, time.Second, retry)

	_, allowed = limiter.allow("extra fixture", now.Add(24*time.Hour))
	require.True(t, allowed)
	require.Equal(t, 1, len(limiter.buckets))
}

func TestMCPToolRateLimiterConcurrentQuota(t *testing.T) {
	limiter := newMCPToolRateLimiter(120, 30)
	now := time.Unix(1000000, 0)
	var allowed atomic.Int32
	var group sync.WaitGroup
	group.Add(100)
	for range 100 {
		go func() {
			defer group.Done()
			if _, ok := limiter.allow("shared fixture", now); ok {
				allowed.Add(1)
			}
		}()
	}
	group.Wait()
	require.Equal(t, int32(30), allowed.Load())
	require.Equal(t, 1, len(limiter.buckets))
	// A large synthetic identity is still consistently throttled.
	longKey := strings.Repeat("x", 100000)
	for range 30 {
		_, ok := limiter.allow(longKey, now)
		require.True(t, ok)
	}
	_, ok := limiter.allow(longKey, now)
	require.False(t, ok)
}

func TestMCPToolRateLimiterBackwardTimeDoesNotResetQuota(t *testing.T) {
	limiter := newMCPToolRateLimiter(60, 1)
	now := time.Unix(1000000, 0)
	_, ok := limiter.allow("fixture", now)
	require.True(t, ok)
	retry, ok := limiter.allow("fixture", now.Add(-time.Hour))
	require.False(t, ok)
	require.Equal(t, time.Second, retry)
	_, ok = limiter.allow("fixture", now.Add(time.Second))
	require.True(t, ok)
}
