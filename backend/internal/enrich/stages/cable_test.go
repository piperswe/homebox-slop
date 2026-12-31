package stages

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

func TestCable_OwnsNoTestOrConnectionFields(t *testing.T) {
	d, ok := enrich.Lookup(enrich.StageCable)
	require.True(t, ok)
	require.ElementsMatch(t, []string{"cable:kind", "cable:lengthMm", "cable:colors", "cable:construction", "cable:shielding", "cable:jacket", "cable:environmentRating", "cable:endpoints"}, d.Owns)
	require.Equal(t, 16, d.Limits.MaxTurns)
}
