// Package skills provides the same embedded files to MCP and the offline exporter.
package skills

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

const (
	root       = "skill://homebox/"
	entrypoint = "SKILL.md"
	reference  = "references/conventions.md"
)

//go:embed inventory-*/SKILL.md conventions.md
var files embed.FS

type Frontmatter struct {
	Name        string `json:"name"        yaml:"name"`
	Description string `json:"description" yaml:"description"`
}

type Resource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
	Path   string `json:"-"`
	Text   string `json:"-"`
}

type Skill struct {
	URI         string      `json:"uri"`
	Frontmatter Frontmatter `json:"frontmatter"`
	Resources   []Resource  `json:"resources"`
}

var loadCatalog = sync.OnceValue(func() []Skill {
	entries, err := load(files)
	if err != nil {
		// Only embedded, build-time inputs can fail here.
		panic(err)
	}
	return entries
})

// Catalog returns an independent copy of the name-sorted manifests.
func Catalog() []Skill {
	entries := slices.Clone(loadCatalog())
	for i := range entries {
		entries[i].Resources = slices.Clone(entries[i].Resources)
	}
	return entries
}

func load(source fs.FS) ([]Skill, error) {
	common, err := fs.ReadFile(source, "conventions.md")
	if err != nil {
		return nil, err
	}
	paths, err := fs.Glob(source, "inventory-*/"+entrypoint)
	if err != nil {
		return nil, err
	}
	var entries []Skill
	for _, file := range paths {
		raw, err := fs.ReadFile(source, file)
		if err != nil {
			return nil, err
		}
		dir := path.Dir(file)
		meta, err := parseFrontmatter(string(raw), dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		entries = append(entries, Skill{
			URI:         root + file,
			Frontmatter: meta,
			Resources:   []Resource{resource(file, raw), resource(dir+"/"+reference, common)},
		})
	}
	return entries, nil
}

func parseFrontmatter(text, name string) (Frontmatter, error) {
	var meta Frontmatter
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	rest, start := strings.CutPrefix(normalized, "---\n")
	header, body, end := strings.Cut(rest, "\n---\n")
	if !start || !end || strings.TrimSpace(body) == "" {
		return meta, fmt.Errorf("expected YAML frontmatter and instructions")
	}
	decoder := yaml.NewDecoder(strings.NewReader(header))
	decoder.KnownFields(true)
	if err := decoder.Decode(&meta); err != nil {
		return meta, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return meta, fmt.Errorf("expected one YAML frontmatter document")
	}
	if meta.Name != name || strings.TrimSpace(meta.Description) == "" {
		return meta, fmt.Errorf("expected name %q and nonempty description", name)
	}
	return meta, nil
}

func resource(file string, data []byte) Resource {
	return Resource{
		URI: root + file, Path: file, Text: string(data),
		Size: len(data), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
	}
}
