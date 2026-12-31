package sources

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestListingAmounts(t *testing.T) {
	for _, tc := range []struct {
		minor int64
		exp   int
		want  string
	}{{29, 2, "0.29"}, {9007199254740993, 0, "9007199254740993"}, {1, 3, "0.001"}, {0, 2, "0.00"}, {-1, 2, ""}} {
		require.Equal(t, tc.want, Listing{AmountMinor: tc.minor, Exponent: tc.exp}.Amount())
	}
}

func TestTokenCache(t *testing.T) {
	var cache TokenCache
	now := time.Now()
	a, b := uuid.New(), uuid.New()
	cache.Store(a, "ebay", "v1", "one", now.Add(2*time.Minute))
	cache.Store(b, "ebay", "v1", "two", now.Add(2*time.Minute))
	require.Equal(t, "one", cache.Lookup(a, "ebay", "v1", now))
	require.Equal(t, "two", cache.Lookup(b, "ebay", "v1", now))
	require.Empty(t, cache.Lookup(a, "other", "v1", now))
	require.Empty(t, cache.Lookup(a, "ebay", "v2", now))
	require.Empty(t, cache.Lookup(a, "ebay", "v1", now.Add(time.Minute)))
}
