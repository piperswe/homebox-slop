package stages

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPurchase_NoWebTools(t *testing.T) {
	d := purchase()
	require.Equal(t, []string{"item_read", "receipt_search", "receipt_get"}, d.Tools)
	require.Equal(t, 12, d.Limits.MaxTurns)
}
