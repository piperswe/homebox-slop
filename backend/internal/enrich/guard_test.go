package enrich

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGuard_BlocksObfuscatedSerial(t *testing.T) {
	g := NewGuard("SN-48213-AB", "000-123", "", "", nil, nil)
	for _, q := range []string{"sn48213ab manual", "SN 48213 AB", "https://x.test/?q=SN%2D48213%2DAB", "SN%252D48213%252DAB", "sn-48213-ab", "%252525252541", "000123"} {
		require.ErrorIs(t, g.Check(q), ErrPrivateOutbound)
	}
	require.NoError(t, g.Check("Sony WH-1000XM4 manual"))
}

func TestGuard_IgnoresShortSecrets(t *testing.T) {
	g := NewGuard("A1", "", "", "", nil, nil)
	require.NoError(t, g.Check("BA12"))
	require.ErrorIs(t, g.Check("a1 steak sauce"), ErrPrivateOutbound)
}

func TestGuard_BlocksVINAndLicenseKey(t *testing.T) {
	g := NewGuard("", "", "TESTVIN0001234567", "frame-998", LicenseKeys(map[string]string{"Activation": "key-12345", "colour": "blue"}), ObservedSecrets("photo-789", "MODEL123", "012345678905", []string{"MODEL123 012345678905 label5678"}))
	for _, s := range []string{"TESTVIN0001234567", "FRAME998", "key12345", "photo789", "LABEL5678"} {
		require.ErrorIs(t, g.Check(s), ErrPrivateOutbound)
	}
	require.NoError(t, g.Check("blue MODEL123 012345678905"))
}
