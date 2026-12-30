package admit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScrub(t *testing.T) {
	for _, s := range []string{"4111 1111 1111 1111", "4111-1111-1111-1111", "ending in 4242", "**** 4242", "xxxx4242", "GB82 WEST 1234 5698 7654 32"} {
		require.Equal(t, "Paid [removed]", Scrub("Paid "+s))
	}
	for _, s := range []string{"USB-C cable 2 m", "4111111111111112"} {
		require.Equal(t, s, Scrub(s))
	}
}
