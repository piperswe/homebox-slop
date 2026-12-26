// Command skillsexport writes standalone skill directories for plugin packaging.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/sysadminsmedia/homebox/backend/internal/mcp/skills"
)

func main() {
	if err := exportSkills("../build"); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func exportSkills(build string) error {
	if err := os.MkdirAll(build, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(build, "skills-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for _, skill := range skills.Catalog() {
		for _, file := range skill.Resources {
			target := filepath.Join(stage, file.Path)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(target, []byte(file.Text), 0o644); err != nil {
				return err
			}
		}
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(build, "skills")
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}
