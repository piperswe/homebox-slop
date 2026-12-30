package receipts

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearch_FindsModelNumberWithoutEmbeddings(t *testing.T) {
	require.InDelta(t, 0.6, tokenScore("Acme ix X10", "Acme cable", "x10"), 1e-8)
	require.Zero(t, tokenScore("X10", "X100", ""))
}
func TestSearch_RanksSemanticMatchWithEmbeddings(t *testing.T) {
	q := []float32{1, 0}
	require.InDelta(t, 1., cosine(q, []float32{4, 0}), 1e-8)
	require.Zero(t, cosine(q, []float32{0, 2}))
	for _, v := range [][]float32{nil, {0, 0}, {1}, {1, float32(math.NaN())}, {float32(math.Inf(1)), 0}} {
		require.False(t, validVector(v, 2))
	}
}
