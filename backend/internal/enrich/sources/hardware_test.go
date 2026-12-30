package sources

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHardwareIDs(t *testing.T) {
	vendor, name, ok := LookupUSB(0x046d, 0xc52b)
	require.True(t, ok)
	require.Contains(t, vendor, "Logitech")
	require.NotEmpty(t, name)
	vendor, name, ok = LookupPCI(0x8086, 0x100e)
	require.True(t, ok)
	require.Contains(t, vendor, "Intel")
	require.NotEmpty(t, name)
	_, _, ok = LookupPCI(0xffff, 0xffff)
	require.False(t, ok)
}
