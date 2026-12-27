package oauth

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSweepPendingRequestsReclaimsCapacity(t *testing.T) {
	p := NewProvider("test-pepper-at-least-32-bytes-long-123456")
	now := time.Now()
	for i := range maxPendingRequests - 1 {
		p.pendingRequests[strconv.Itoa(i)] = pendingEntry{expiresAt: now.Add(-time.Second)}
	}
	p.pendingRequests["valid"] = pendingEntry{expiresAt: now.Add(time.Hour)}

	require.Equal(t, maxPendingRequests-1, p.SweepExpiredPending())
	require.Len(t, p.pendingRequests, 1)
	_, _, ok := p.PeekPendingRequest("valid")
	require.True(t, ok)
	_, _, err := p.StorePendingRequest(PendingRequest{})
	require.NoError(t, err)

	// Capacity checks must also recover when new work arrives before the
	// next scheduled cleanup.
	p.pendingRequests = map[string]pendingEntry{}
	for i := range maxPendingRequests {
		p.pendingRequests[strconv.Itoa(i)] = pendingEntry{expiresAt: now.Add(-time.Second)}
	}
	handle, _, err := p.StorePendingRequest(PendingRequest{})
	require.NoError(t, err)
	require.NotEmpty(t, handle)
	require.Len(t, p.pendingRequests, 1)
}
