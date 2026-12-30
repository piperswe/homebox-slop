package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const captureFixture = `{"model":"MODEL","messages":[{"role":"system","content":"read"},{"role":"user","content":[{"type":"text","text":"page"},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,AQ=="}}]}],"response_format":{"type":"json_schema","json_schema":{"name":"receipt","schema":{"type":"object"},"strict":true}},"max_tokens":2400,"temperature":0,"store":false,"stream":false}`

const (
	schemaMode    = "json_schema"
	wireContent   = "content"
	wireInput     = "input"
	wireModel     = "model"
	wireDocuments = "documents"
	objectMode    = "json_object"
)

func TestCaptureTranslation(t *testing.T) {
	for _, model := range []string{"openai/Private/One", "Customer/Foo", "gpt-5", "gpt-4.1"} {
		for _, op := range []string{opChat, opResponses} {
			for _, mode := range []string{schemaMode, objectMode} {
				for i, reason := range []string{"", "low", "medium", "high", "minimal"} {
					checkCaptureWire(t, model, op, mode, reason, i)
				}
			}
		}
	}
}

func checkCaptureWire(t *testing.T, model, op, mode, reason string, i int) {
	t.Helper()
	limit := []int{1, 16, 2000, 8, 1}[i]
	p := Profile{Model: model, Operation: op, OutputMode: mode, OutputLimit: limit, Reasoning: reason}
	input := strings.ReplaceAll(captureFixture, "MODEL", model)
	want := map[string]any{wireModel: model, "store": false, "stream": false}
	if i%2 == 0 {
		p.Temperature = new(float64)
		want["temperature"] = 0
	}
	prompt := "read"
	format := map[string]any{"type": mode}
	schema := map[string]any{"name": "receipt", "schema": map[string]string{"type": "object"}, "strict": true}
	switch {
	case mode == objectMode:
		prompt += ` Return only JSON matching {"json_schema":{"name":"receipt","schema":{"type":"object"},"strict":true},"type":"json_schema"}`
	case op == opChat:
		format["json_schema"] = schema
	default:
		for k, v := range schema {
			format[k] = v
		}
	}
	var parts json.RawMessage
	if op == opChat {
		parts = json.RawMessage(`[{"type":"text","text":"page"},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,AQ=="}}]`)
		want["max_tokens"], want["response_format"] = limit, format
		if reason != "" {
			want["reasoning_effort"] = reason
		}
	} else {
		parts = json.RawMessage(`[{"type":"input_text","text":"page"},{"type":"input_image","image_url":"data:image/jpeg;base64,AQ=="}]`)
		want["max_output_tokens"], want["text"] = limit, map[string]any{"format": format}
		if reason != "" {
			want["reasoning"] = map[string]string{"effort": reason}
		}
	}
	key := "messages"
	if op == opResponses {
		key = wireInput
	}
	want[key] = []any{map[string]any{"role": "system", wireContent: prompt}, map[string]any{"role": "user", wireContent: parts}}
	got, err := captureBody(t.Context(), p, []byte(input))
	require.NoError(t, err)
	assertWire(t, want, got)
}

func assertWire(t *testing.T, want, got any) {
	t.Helper()
	expected, err := json.Marshal(want)
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(raw))
}

func TestSearchTranslation(t *testing.T) {
	p := Profile{Model: "openai/Private/One", Dimensions: 3}
	for _, docs := range [][]string{{""}, {"a"}, {"a", "", "b"}} {
		m, err := embeddingBody(p, docs, "query", false)
		require.NoError(t, err)
		assertWire(t, map[string]any{wireModel: p.Model, "dimensions": 3, "task": "query", wireInput: docs}, m)
		m, err = rerankBody(p.Model, "q", docs)
		require.NoError(t, err)
		assertWire(t, map[string]any{wireModel: p.Model, "query": "q", wireDocuments: docs, "top_n": len(docs)}, m)
	}
}

func TestResponsesNormalization(t *testing.T) {
	const message = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`
	for _, out := range []string{"", message + "," + message, strings.Replace(message, "output_text", "refusal", 1), strings.Replace(message, "ok", " ", 1)} {
		_, err := responseContent([]byte(`{"status":"completed","output":[` + out + `]}`))
		require.ErrorIs(t, err, errProtocol)
	}
	_, err := responseContent([]byte(`{"status":"incomplete","output":[` + message + `]}`))
	require.ErrorIs(t, err, errProtocol)
	raw, err := responseContent([]byte(`{"status":"completed","output":[{"type":"reasoning"},` + message + `]}`))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"content":"ok"`)
	require.Contains(t, string(raw), `"finish_reason":"stop"`)
}

func TestTranslatedCaptureRetry(t *testing.T) {
	sent := make(chan []byte, 3)
	r := admissionRoute(t, func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		sent <- body
		if len(sent) == 1 {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[]}`)
	})
	r.target.Provider = providerRouter
	r.connection.Attempts = 2
	r.profile.Operation, r.profile.OutputLimit, r.profile.OutputMode = opChat, 1, "json_schema"
	b := Binding{route: r}
	ctx := t.Context()
	_, err := b.generate(ctx, []byte(captureFixture))
	require.ErrorIs(t, err, ErrInvalid)
	_, err = b.invoke(ctx, []byte(`{"model":"Example/Arbitrary"}`), 1024, nil)
	require.ErrorIs(t, err, ErrPolicy)
	require.Empty(t, sent)
	var count int
	require.NoError(t, r.runtime.db.QueryRow("SELECT count(*) FROM ai_usage").Scan(&count))
	require.Zero(t, count)
	_, err = b.generate(ctx, []byte(strings.ReplaceAll(captureFixture, "MODEL", r.profile.Model)))
	require.NoError(t, err)
	require.Len(t, sent, 2)
	raw := <-sent
	require.Equal(t, raw, <-sent)
	var body map[string]any
	require.NoError(t, json.Unmarshal(raw, &body))
	require.Equal(t, false, body["store"])
	require.Equal(t, map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}, body["provider"])
}

func TestSingleTextCapture(t *testing.T) {
	input := strings.Replace(captureFixture, `,{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,AQ=="}}`, "", 1)
	for _, op := range []string{opChat, opResponses} {
		m, err := captureBody(t.Context(), Profile{Model: "MODEL", Operation: op, OutputLimit: 100, OutputMode: schemaMode}, []byte(input))
		require.NoError(t, err)
		key, kind := "messages", "text"
		if op == opResponses {
			key, kind = wireInput, "input_text"
		}
		assertWire(t, []any{map[string]string{"role": "system", wireContent: "read"}, map[string]any{"role": "user", wireContent: []any{map[string]string{"type": kind, "text": "page"}}}}, m[key])
	}
}

// Exercise the actual nested schemas so a converter upgrade cannot silently
// weaken required fields or drop task-specific constraints.
func TestCaptureSchemaParity(t *testing.T) {
	for _, task := range []string{config.CaptureInvoice, config.CaptureOdometer} {
		t.Run(task, func(t *testing.T) {
			model := config.CaptureModel{Model: "private/reader", Vision: true}
			var input []byte
			extractor := docextract.Managed(model, func(_ context.Context, body []byte) ([]byte, error) {
				input = body
				return nil, ErrProvider
			})
			_, err := extractor.Extract(t.Context(), capture.Task(task), []docextract.Page{{Number: 1, JPEG: []byte{1}}})
			require.ErrorIs(t, err, ErrProvider)
			var original struct {
				Format map[string]any `json:"response_format"`
			}
			require.NoError(t, json.Unmarshal(input, &original))
			for _, op := range []string{opChat, opResponses} {
				body, err := captureBody(t.Context(), Profile{Model: model.Model, Operation: op, OutputMode: schemaMode, OutputLimit: 2000}, input)
				require.NoError(t, err)
				if op == opChat {
					require.Equal(t, original.Format, body["response_format"])
					continue
				}
				format := body["text"].(map[string]any)["format"].(map[string]any)
				require.Equal(t, original.Format["type"], format["type"])
				delete(format, "type")
				require.Equal(t, original.Format["json_schema"], format)
			}
		})
	}
}
