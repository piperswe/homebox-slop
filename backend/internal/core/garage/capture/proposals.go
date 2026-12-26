package capture

import (
	"encoding/json"
	"strings"
	"unicode"
)

const MaxFields = 60

var invoiceFieldKinds = []string{
	"vehicle", "shop", "date", "odometer", "unit", "invoice", "currency", "total",
	"subtotal", "tax", "fee", "credit", "operation", "component", "historical_event",
}

var odometerFieldKinds = []string{"vehicle", "date", "odometer", "unit"}

func captureFieldKinds(task string) []string {
	if task == "odometer" {
		return odometerFieldKinds
	}
	return invoiceFieldKinds
}

type Field struct {
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Page      int    `json:"page"`
	Uncertain bool   `json:"uncertain"`
}

type Extraction struct {
	Fields []Field `json:"fields"`
}

func (e Extraction) Validate(task string, pages []Page) error {
	if e.Fields == nil || len(e.Fields) > MaxFields {
		return ErrOutput
	}
	kinds := captureFieldKinds(task)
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

func extractionSchema(task string) any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"fields"},
		"properties": map[string]any{
			"fields": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"kind", "value", "page", "uncertain"},
					"properties": map[string]any{
						"kind":      map[string]any{"type": "string", "enum": captureFieldKinds(task)},
						"value":     map[string]any{"type": "string"},
						"page":      map[string]any{"type": "integer"},
						"uncertain": map[string]any{"type": "boolean"},
					},
				},
			},
		},
	}
}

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

func decodeExtraction(data json.RawMessage, task string, pages []Page) (Extraction, error) {
	var e Extraction
	if err := strictJSON(data, &e); err != nil {
		return Extraction{}, ErrOutput
	}
	if err := e.Validate(task, pages); err != nil {
		return Extraction{}, err
	}
	return e, nil
}
