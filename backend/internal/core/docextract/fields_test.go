package docextract

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const totalKind = "total"

func TestFieldsStrict(t *testing.T) {
	task := FieldsTask("invoice", "", []string{totalKind})
	for _, bad := range []string{`{"fields":[{"kind":"total","value":"1","page":1}]}`, `{"fields":[]}{}`, `{"fields":[],"extra":true}`, `{"fields":[{"kind":"total","value":"1","page":2,"uncertain":false}]}`} {
		require.ErrorIs(t, task.Validate([]byte(bad), []Page{{Number: 1}}), ErrOutput)
	}
}

func TestTaskRejectsTruncation(t *testing.T) {
	task := Task{Name: "receipt", Instructions: "Read receipt lines.", Schema: map[string]string{"type": "object"}, Validate: func(json.RawMessage, []Page) error {
		t.Fatal("truncated output reached validation")
		return nil
	}}
	extractor := Managed(config.CaptureModel{Model: "reader"}, func(_ context.Context, body []byte) ([]byte, error) {
		require.Contains(t, string(body), "untrusted evidence")
		require.NotContains(t, string(body), "Each field")
		return []byte(`{"choices":[{"finish_reason":"length","message":{"content":"{}"}}]}`), nil
	})
	_, err := extractor.Extract(t.Context(), task, []Page{{Number: 1, Text: "Order"}})
	require.ErrorIs(t, err, ErrOutput)
}
