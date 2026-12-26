package skills

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

func TestCatalog(t *testing.T) {
	var names []string
	for _, skill := range Catalog() {
		name := skill.Frontmatter.Name
		names = append(names, name)
		require.Equal(t, root+name+"/"+entrypoint, skill.URI)
		require.Len(t, skill.Resources, 2)
		require.Equal(t, skill.URI, skill.Resources[0].URI)
		require.Contains(t, skill.Resources[0].Text, "("+reference+")")
		require.Equal(t, root+name+"/"+reference, skill.Resources[1].URI)
		for _, file := range skill.Resources {
			require.Equal(t, root+file.Path, file.URI)
			require.NotEmpty(t, file.Text)
			require.Equal(t, len(file.Text), file.Size)
			require.Equal(t, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(file.Text))), file.Digest)
		}
	}
	require.Equal(t, []string{
		"inventory-audit", "inventory-enrichment", "inventory-import", "inventory-insurance", "inventory-intake",
		"inventory-maintenance", "inventory-organization", "inventory-reconciliation", "inventory-search", "inventory-valuation",
	}, names)
}

func TestBadFrontmatter(t *testing.T) {
	for _, text := range []string{
		"no header", "---\nname: audit\n---\nbody",
		"---\nname: wrong\ndescription: example\n---\nbody",
		"---\nname: audit\ndescription: example\nunknown: omitted\n---\nbody",
	} {
		_, err := parseFrontmatter(text, "audit")
		require.Error(t, err)
	}
}

// Check the actual examples against the current model-visible registry. Close
// object schemas for this test so misspelled keys cannot be silently ignored.
func TestSkillExamples(t *testing.T) {
	available := map[string]tools.ToolDef{}
	for _, tool := range tools.ActiveTools(&tools.Env{}) {
		available[tool.Name] = tool
	}
	toolRef := regexp.MustCompile("`([a-z]+_[a-z_]+)`")
	for _, skill := range Catalog() {
		t.Run(skill.Frontmatter.Name, func(t *testing.T) {
			for _, file := range skill.Resources {
				for _, match := range toolRef.FindAllStringSubmatch(file.Text, -1) {
					if match[1] != "service_manual" && match[1] != "already_exists" {
						require.Contains(t, available, match[1])
					}
				}
			}
			_, block, found := strings.Cut(skill.Resources[0].Text, "```json\n")
			require.True(t, found)
			example, _, closed := strings.Cut(block, "\n```")
			require.True(t, closed)
			var call struct {
				Name      string
				Arguments map[string]any
			}
			require.NoError(t, json.Unmarshal([]byte(example), &call))
			require.Contains(t, available, call.Name)
			tool := available[call.Name]
			if tool.Write {
				require.Equal(t, true, call.Arguments["dryRun"])
			}
			raw, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			var schema jsonschema.Schema
			require.NoError(t, json.Unmarshal(raw, &schema))
			closeObjects(&schema)
			resolved, err := schema.Resolve(nil)
			require.NoError(t, err)
			require.NoError(t, resolved.Validate(call.Arguments))
		})
	}
}

func closeObjects(schema *jsonschema.Schema) {
	if schema.Properties != nil {
		schema.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	}
	for _, property := range schema.Properties {
		closeObjects(property)
	}
	if schema.Items != nil {
		closeObjects(schema.Items)
	}
}
