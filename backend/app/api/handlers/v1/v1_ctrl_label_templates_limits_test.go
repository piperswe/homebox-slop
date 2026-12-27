package v1

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssetLabelRangeAtIntegerBoundary(t *testing.T) {
	count, err := assetLabelRangeCount(math.MaxInt, math.MaxInt)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	const start = math.MaxInt - maxAssetLabelRange + 1
	count, err = assetLabelRangeCount(start, math.MaxInt)
	require.NoError(t, err)
	require.Equal(t, maxAssetLabelRange, count)
	var last int
	for offset := 0; offset < count; offset++ {
		last = start + offset
	}
	require.Equal(t, math.MaxInt, last)

	for _, pair := range [][2]int{{0, 1}, {-1, 10}, {1, 0}, {2, 1}, {1, math.MaxInt}} {
		_, err := assetLabelRangeCount(pair[0], pair[1])
		require.Error(t, err)
	}
}
