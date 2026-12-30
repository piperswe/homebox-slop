package enrich

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func fileHash(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func markdownText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < ' ' {
			r = ' '
		}
		if strings.ContainsRune("\\[]()*_<>!`#|~&", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// BuildManifest renders only stable findings, independent of proposal order,
// retrieval date, attachment IDs and the reuse of an existing original.
func BuildManifest(id Identity, platforms []spec.PlatformStatus, files []spec.FileOutcome) []byte {
	var rows, items []string
	for _, p := range platforms {
		rows = append(rows, fmt.Sprintf("- %s %s %s %s %s %s", markdownText(p.Platform), markdownText(p.Architecture), markdownText(p.Status), markdownText(p.Version), markdownText(p.SHA256), markdownText(p.URL)))
	}
	for _, f := range files {
		if !accepted(f) {
			continue
		}
		if f.Link {
			items = append(items, "- Link "+markdownText(f.URL))
			continue
		}
		items = append(items, fmt.Sprintf("- File %s %s %s", markdownText(f.Filename), markdownText(f.SHA256), markdownText(f.URL)))
	}
	slices.Sort(rows)
	slices.Sort(items)
	return fmt.Appendf(nil, "# %s %s driver and firmware manifest\n\n## Platforms\n\n%s\n\n## Files and links\n\n%s\n", markdownText(id.Brand), markdownText(id.Model), strings.Join(rows, "\n"), strings.Join(slices.Compact(items), "\n"))
}

func manifestTitle(id Identity, day string) string {
	return fmt.Sprintf("%s %s driver and firmware manifest (%s)", id.Brand, id.Model, day)
}
