package garage

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReviewDisplayQuantityIsAcceptedAsInput(t *testing.T) {
	for _, tc := range []struct {
		dimension           Dimension
		raw, from, to, want string
	}{
		{Distance, "1", "km", "mi", "0.621371"},
		{Distance, "0.123457", "mi", "km", "0.198685"},
		{Duration, "1", "min", "h", "0.016667"},
		{Duration, "0.123455", "h", "min", "7.4073"},
		{Volume, "1", "L", usGallonUnit, "0.264172"},
		{Volume, "1", usGallonUnit, "L", "3.785412"},
		{Volume, "0.654321", usGallonUnit, usGallonUnit, "0.654321"},
		{Cycles, "00017", "cycles", "cycles", "17"},
		{Distance, "0", "km", "mi", "0"},
		{Distance, "999999999999.123456", "km", "km", "999999999999.123456"},
	} {
		t.Run(string(tc.dimension)+"/"+tc.from+"-to-"+tc.to+"/"+tc.raw, func(t *testing.T) {
			normalized, err := NormalizeQuantity(tc.raw, tc.from, tc.dimension)
			require.NoError(t, err)
			displayed, err := DisplayQuantity(normalized, tc.to, tc.dimension)
			require.NoError(t, err)
			reentered, err := NormalizeQuantity(displayed, tc.to, tc.dimension)
			require.NoError(t, err, "display decimal %q must be an accepted entry", displayed)
			require.Equal(t, tc.want, displayed)
			exact, _ := new(big.Rat).SetString(normalized)
			entered, _ := new(big.Rat).SetString(reentered)
			factor, err := unitFactor(tc.dimension, tc.to)
			require.NoError(t, err)
			// A converted decimal is a presentation approximation. Retain
			// exact source normalization; re-entry differs by at most half
			// the last permitted decimal unit in the selected display unit.
			delta := new(big.Rat).Abs(new(big.Rat).Sub(exact, entered))
			maxDelta := new(big.Rat).Mul(factor, big.NewRat(1, 2_000_000))
			require.LessOrEqual(t, delta.Cmp(maxDelta), 0)
			if tc.from == tc.to {
				require.Equal(t, normalized, reentered)
			}
			source, err := NormalizeQuantity(tc.raw, tc.from, tc.dimension)
			require.NoError(t, err)
			require.Equal(t, normalized, source)
		})
	}
}
