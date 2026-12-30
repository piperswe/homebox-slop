package enrich

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// FileInputs separates the public category/hash list from the private
// fingerprint. Originals arrive newest first, including old manifests.
func FileInputs(d Definition, items []repo.EnrichAttachment, s repo.EnrichSettings) (json.RawMessage, json.RawMessage) {
	type entry struct {
		Category string `json:"category"`
		Hash     string `json:"sha256,omitempty"`
	}
	public := []entry{}
	var keys []string
	manifest := false
	for _, a := range items {
		if a.Basis == manifestBasis {
			if manifest || !slices.Contains(d.Owns, driverManifest) {
				continue
			}
			manifest = true
		} else if !slices.Contains(d.Owns, "attachment:"+a.Category) {
			continue
		}
		key, hash := a.SHA256, a.SHA256
		if a.Link {
			hash = ""
			key = fileHash([]byte(a.Path))
		} else if key == "" {
			key = a.ID.String()
		}
		public = append(public, entry{a.Category, hash})
		keys = append(keys, a.Category+":"+key)
	}
	slices.SortFunc(public, func(a, b entry) int { return strings.Compare(a.Category+":"+a.Hash, b.Category+":"+b.Hash) })
	slices.Sort(keys)
	return writerJSON(public), writerJSON(append(keys, s.ProductPolicy(string(d.Stage))))
}

func fileInputKey(d Definition) string { return "files:" + string(d.Stage) }
