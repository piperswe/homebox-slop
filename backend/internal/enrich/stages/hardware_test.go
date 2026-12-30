package stages

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

func TestHardwareToolStageMatrix(t *testing.T) {
	for _, d := range enrich.Definitions() {
		require.Equal(t, d.Stage == enrich.StageIdentify || d.Stage == enrich.StageDrivers, slices.Contains(d.Tools, "hardware_id"), d.Stage)
	}
}
