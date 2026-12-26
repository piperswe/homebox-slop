package services

import (
	"archive/zip"
	"bytes"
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

func TestGarageExportChecksRestoreManifestBudget(t *testing.T) {
	for _, size := range []uint64{maxImportManifestBytes, maxImportManifestBytes + 1} {
		var archive bytes.Buffer
		writer := zip.NewWriter(&archive)
		manifest, err := writer.CreateHeader(&zip.FileHeader{Name: manifestFile, Method: zip.Store})
		require.NoError(t, err)
		_, err = manifest.Write(bytes.Repeat([]byte{' '}, int(size)))
		require.NoError(t, err)
		require.NoError(t, writer.Close())

		err = checkExportArchiveBudget(t.Context(), bytes.NewReader(archive.Bytes()), int64(archive.Len()))
		if size == maxImportManifestBytes {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "manifest exceeds collection restore limit of 1048576 bytes, measured 1048577")
		}
	}
}
