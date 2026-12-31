package docextract

import (
	"encoding/json"
	"strings"
	"unicode"
)

// MaxFields bounds a single cited draft.
const MaxFields = 60

// Field is one observed value with a citation to its original page.
type Field struct {
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Page      int    `json:"page"`
	Uncertain bool   `json:"uncertain"`
}

// Fields contains the observations returned by a cited extraction task.
type Fields struct {
	Fields []Field `json:"fields"`
}

// Validate checks values against the approved field kinds and page numbers.
func (e Fields) Validate(kinds []string, pages []Page) error {
	if e.Fields == nil || len(e.Fields) > MaxFields {
		return ErrOutput
	}

	allowed := make(map[string]bool, len(kinds))
	for _, kind := range kinds {
		allowed[kind] = true
	}
	selected := make(map[int]bool, len(pages))
	for _, page := range pages {
		selected[page.Number] = true
	}
	for _, f := range e.Fields {
		if !allowed[f.Kind] || !selected[f.Page] || strings.TrimSpace(f.Value) == "" ||
			!ValidText(f.Value, 400) || strings.ContainsFunc(f.Value, unicode.IsControl) {
			return ErrOutput
		}
	}
	return nil
}

func extractionSchema(kinds []string) any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"fields"},
		"properties": map[string]any{
			"fields": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"kind", "value", "page", "uncertain"},
					"properties": map[string]any{
						"kind":      map[string]any{"type": "string", "enum": kinds},
						"value":     map[string]any{"type": "string"},
						"page":      map[string]any{"type": "integer"},
						"uncertain": map[string]any{"type": "boolean"},
					},
				},
			},
		},
	}
}

// UnmarshalJSON distinguishes a missing uncertainty flag from explicit false.
func (f *Field) UnmarshalJSON(data []byte) error {
	var in struct {
		Kind      string `json:"kind"`
		Value     string `json:"value"`
		Page      int    `json:"page"`
		Uncertain *bool  `json:"uncertain"`
	}
	if err := strictJSON(data, &in); err != nil || in.Uncertain == nil {
		return ErrOutput
	}
	*f = Field{Kind: in.Kind, Value: in.Value, Page: in.Page, Uncertain: *in.Uncertain}
	return nil
}

// DecodeFields validates a complete reply before exposing typed fields.
func DecodeFields(data json.RawMessage, kinds []string, pages []Page) (Fields, error) {
	var e Fields
	if err := strictJSON(data, &e); err != nil {
		return Fields{}, ErrOutput
	}
	if err := e.Validate(kinds, pages); err != nil {
		return Fields{}, err
	}
	return e, nil
}

// FieldsTask binds a closed set of field kinds to both schema and validator.
func FieldsTask(name, instructions string, kinds []string) Task {
	return Task{Name: name, Instructions: instructions, Schema: extractionSchema(kinds), Validate: func(raw json.RawMessage, pages []Page) error {
		_, err := DecodeFields(raw, kinds, pages)
		return err
	}}
}
