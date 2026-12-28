package garage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHasInventoryDateUsesUTC(t *testing.T) {
	first := time.Date(100, time.January, 1, 0, 0, 0, 0, time.UTC)
	require.True(t, HasInventoryDate(first.In(time.FixedZone("west", -3600))))
	require.False(t, HasInventoryDate(first.Add(-time.Second).In(time.FixedZone("east", 3600))))
}
