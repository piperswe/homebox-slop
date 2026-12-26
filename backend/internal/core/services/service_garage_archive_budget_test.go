package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGarageExportChecksRestoreRowBudgets(t *testing.T) {
	dir := t.TempDir()
	// These are synthetic rows. The test covers the exporter boundary without
	// producing a large compressed archive or altering the importer limits.
	row := map[string]any{"value": ""}
	serialized, err := json.Marshal(row)
	require.NoError(t, err)
	row["value"] = strings.Repeat("a", maxImportJSONRowBytes-len(serialized))
	require.NoError(t, spoolZipTable(t.Context(), dir, "within.json", []map[string]any{row}))
	stat, err := os.Stat(filepath.Join(dir, "within.json"))
	require.NoError(t, err)
	require.Equal(t, int64(maxImportJSONRowBytes+3), stat.Size())
	row["value"] = row["value"].(string) + "a"
	require.ErrorContains(t, spoolZipTable(t.Context(), dir, "outside.json", []map[string]any{row}), "backup row exceeds")
	require.ErrorContains(t, spoolZipTable(t.Context(), dir, "too-many.json", make([]map[string]any, maxImportRowsPerTable+1)),
		"backup table exceeds collection restore limit")
}
