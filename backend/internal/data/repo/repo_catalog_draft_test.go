package repo

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestCatalogBaselineEchoRequiresStoredLifetime(t *testing.T) {
	require.True(t, matchesCatalogBaseline("", "", "h", garage.Duration))
	require.False(t, matchesCatalogBaseline("0", "", "h", garage.Duration))
	require.False(t, matchesCatalogBaseline("0.016667", "", "h", garage.Duration))
}
