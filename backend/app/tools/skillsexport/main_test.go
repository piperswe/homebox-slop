package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/skills"
)

func TestExportSkills(t *testing.T) {
	build := t.TempDir()
	require.NoError(t, exportSkills(build))
	output := filepath.Join(build, "skills")
	stale := filepath.Join(output, "retired.md")
	require.NoError(t, os.WriteFile(stale, []byte("old"), 0o600))
	require.NoError(t, exportSkills(build))
	require.NoFileExists(t, stale)
	for _, skill := range skills.Catalog() {
		for _, resource := range skill.Resources {
			raw, err := os.ReadFile(filepath.Join(output, resource.Path))
			require.NoError(t, err)
			require.Equal(t, resource.Text, string(raw))
		}
	}
}
