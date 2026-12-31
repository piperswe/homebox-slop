//go:build enrichtest

package sources

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOfflineResearch(t *testing.T) {
	hits, err := FixtureSearch().Search(t.Context(), "lamp", 10)
	require.NoError(t, err)
	require.Empty(t, hits)
	client := NewPublicClient(time.Second, 4096, Guard{}, nil, nil)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com", nil)
	require.NoError(t, err)
	_, err = client.Do("fetch", req)
	require.ErrorContains(t, err, "offline")
}
