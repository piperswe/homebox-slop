package main

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestExportSkillsConcurrent(t *testing.T) {
	build := t.TempDir()
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { errs <- exportSkills(build) }()
	}
	for range cap(errs) {
		require.NoError(t, <-errs)
	}
	for _, skill := range skills.Catalog() {
		for _, file := range skill.Resources {
			path := filepath.Join(build, "skills", file.Path)
			stat, err := os.Stat(path)
			require.NoError(t, err)
			if runtime.GOOS != "windows" {
				require.Equal(t, os.FileMode(0o644), stat.Mode().Perm())
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, file.Text, string(data))
		}
	}
}
