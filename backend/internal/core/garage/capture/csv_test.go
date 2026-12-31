package capture

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCaptureCSVLimits(t *testing.T) {
	preview, err := ReadCSV([]byte("Type,When,Units,Value\nreading,2025-04-03,km,192\nreading,2025-03-02,hours,140\n"),
		map[string]string{"kind": "Type", "date": "When", "unit": "Units", "value": "Value"}, "2026-01-01")
	require.NoError(t, err)
	require.Empty(t, preview.Rows[0].Problems)
	require.NotEmpty(t, preview.Rows[1].Problems)
	_, err = ReadCSV([]byte("kind,date\n"+strings.Repeat("history,\n", MaxCSVRows+1)), nil, "2026-01-01")
	require.ErrorIs(t, err, ErrCSV)
}
