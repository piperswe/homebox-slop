package services

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCapturedMoneyUsesDecimalSyntax(t *testing.T) {
	for _, value := range []string{"0x10", "0b10", "1e2", "1_000", "1/2"} {
		_, err := captureAmount(value)
		require.Error(t, err, value)
	}
	amount, err := captureAmount("010")
	require.NoError(t, err)
	require.Equal(t, "10", amount.RatString())
}

func TestCaptureMoneyConflictScope(t *testing.T) {
	conflicts := map[string]bool{"vehicle": true, "date": true}
	require.False(t, captureMoneyConflicts(conflicts))
	conflicts["tax"] = true
	require.True(t, captureMoneyConflicts(conflicts))
}
