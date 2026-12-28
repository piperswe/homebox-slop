package reporting

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// CSVLocationPathJSON preserves location names that are ambiguous in the editable path.
	CSVLocationPathJSON = "HB.location_path_json"
	// CSVTagsJSON preserves tag names that are ambiguous in the editable tag list.
	CSVTagsJSON         = "HB.tags_json"
	maxCSVNameListBytes = 16 << 10
	maxCSVNames         = 128
	maxCSVNameBytes     = 255
)

func validCSVName(name string) bool {
	return len(name) <= maxCSVNameBytes && utf8.ValidString(name) && strings.TrimSpace(name) != ""
}

func readCSVNames(raw string) ([]string, error) {
	raw = strings.TrimSpace(restoreCSVCell(raw))
	if raw == "" {
		return nil, nil
	}
	if len(raw) > maxCSVNameListBytes || !utf8.ValidString(raw) {
		return nil, fmt.Errorf("name list exceeds %d bytes or contains invalid UTF-8", maxCSVNameListBytes)
	}
	var decoded []*string
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil || decoded == nil || len(decoded) > maxCSVNames {
		return nil, fmt.Errorf("expected a JSON array of at most %d names", maxCSVNames)
	}
	names := make([]string, 0, len(decoded))
	for _, name := range decoded {
		if name == nil || !validCSVName(*name) {
			return nil, fmt.Errorf("expected nonblank names of at most %d bytes", maxCSVNameBytes)
		}
		names = append(names, *name)
	}
	return names, nil
}

func writeCSVNames(names []string) (string, error) {
	if len(names) == 0 {
		return "[]", nil
	}
	if len(names) > maxCSVNames {
		return "", fmt.Errorf("name list exceeds %d names", maxCSVNames)
	}
	for _, name := range names {
		if !validCSVName(name) {
			return "", fmt.Errorf("expected nonblank names of at most %d bytes", maxCSVNameBytes)
		}
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return "", err
	}
	if len(raw) > maxCSVNameListBytes {
		return "", fmt.Errorf("name list exceeds %d bytes", maxCSVNameListBytes)
	}
	return neutralizeCSVCell(string(raw)), nil
}
