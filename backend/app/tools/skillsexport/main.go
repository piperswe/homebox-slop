// Command skillsexport writes standalone skill directories for plugin packaging.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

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
	// Normalize permissions only inside our staging tree. Mkdir and WriteFile
	// modes are both filtered by the caller's umask.
	if err := filepath.WalkDir(stage, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if entry.IsDir() {
			mode = 0o755
		}
		return os.Chmod(path, mode)
	}); err != nil {
		return err
	}

	release, err := lockSkillsExport(build)
	if err != nil {
		return err
	}
	defer release()

	dest := filepath.Join(build, "skills")
	// A unique sibling backup keeps the previous export recoverable if
	// publishing fails. Other exporters only touch their own staging trees.
	backupRoot, err := os.MkdirTemp(build, ".skills-backup-")
	if err != nil {
		return err
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(backupRoot)
		}
	}()
	backup := filepath.Join(backupRoot, "skills")
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		if restoreErr := os.Rename(backup, dest); restoreErr != nil && !errors.Is(restoreErr, os.ErrNotExist) {
			keepBackup = true
			return errors.Join(err, fmt.Errorf("restore from %s: %w", backup, restoreErr))
		}
		return err
	}
	return nil
}

func lockSkillsExport(build string) (func(), error) {
	lock := filepath.Join(build, ".skills-export.lock")
	deadline := time.Now().Add(10 * time.Second)
	for {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(lock) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting to publish skills: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
