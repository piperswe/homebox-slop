package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestCaptureSelectedPDFPages(t *testing.T) {
	for _, binary := range []string{"pdfinfo", "pdftotext", "pdftoppm", "pdfimages"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip("install Poppler to verify PDF text and render processing")
		}
	}
	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.SetFont("Helvetica", "", 12)
	pdf.AddPage()
	pdf.Cell(100, 10, "Synthetic service invoice 9021, subtotal 150.00")
	pdf.AddPage()
	pdf.Rect(10, 20, 30, 30, "F")
	pdf.AddPage()
	pdf.Cell(100, 10, "Unselected page with a private synthetic note")
	var original bytes.Buffer
	require.NoError(t, pdf.Output(&original))

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	kind, count, err := Describe(ctx, original.Bytes())
	require.NoError(t, err)
	require.Equal(t, "pdf", kind)
	require.Equal(t, 3, count)
	selected, err := Selected(count, []int{2, 1})
	require.NoError(t, err)
	pages, err := Prepare(ctx, original.Bytes(), kind, selected)
	require.NoError(t, err)
	require.Len(t, pages, 2)
	require.Contains(t, pages[0].Text, "subtotal 150.00")
	require.Empty(t, pages[0].JPEG)
	require.Empty(t, pages[1].Text)
	require.NotEmpty(t, pages[1].JPEG)
	_, err = Selected(count, []int{1, 1})
	require.ErrorIs(t, err, ErrPages)
}

func TestCaptureImageAndCSVLimits(t *testing.T) {
	imageData := image.NewRGBA(image.Rect(0, 0, 2600, 1900))
	for x := 260; x < 1600; x++ {
		y := 200 + x/7
		imageData.Set(x, y, color.White)
	}
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, imageData))
	kind, count, err := Describe(t.Context(), original.Bytes())
	require.NoError(t, err)
	require.Equal(t, "image", kind)
	require.Equal(t, 1, count)
	pages, err := Prepare(t.Context(), original.Bytes(), kind, []int{1})
	require.NoError(t, err)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(pages[0].JPEG))
	require.NoError(t, err)
	require.Equal(t, "jpeg", format)
	require.Equal(t, MaxImageEdge, cfg.Width)

	preview, err := ReadCSV([]byte("Type,When,Units,Value\nreading,2025-04-03,km,192\nreading,2025-03-02,hours,140\n"),
		map[string]string{"kind": "Type", "date": "When", "unit": "Units", "value": "Value"}, "2026-01-01")
	require.NoError(t, err)
	require.Empty(t, preview.Rows[0].Problems)
	require.NotEmpty(t, preview.Rows[1].Problems)
	_, err = ReadCSV([]byte("kind,date\n"+strings.Repeat("history,\n", MaxCSVRows+1)), nil, "2026-01-01")
	require.ErrorIs(t, err, ErrCSV)
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCaptureProviderFixtures(t *testing.T) {
	cases := []struct {
		provider string
		model    string
		reply    string
		native   bool
		vision   bool
	}{
		{config.OpenRouterCaptureProvider, "openai/gpt-4.1-mini", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"fields\":[{\"kind\":\"total\",\"value\":\"125.00\",\"page\":2,\"uncertain\":false}]}"}}]}`, false, true},
		{config.WorkersAIProvider, "@cf/google/gemma-4-26b-a4b-it", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"fields\":[{\"kind\":\"total\",\"value\":\"125.00\",\"page\":2,\"uncertain\":false}]}"}}]}`, false, true},
		{config.WorkersAIProvider, "@cf/meta/llama-3.3-70b-instruct-fp8-fast", `{"success":true,"result":{"response":{"fields":[{"kind":"total","value":"125.00","page":2,"uncertain":false}]}}}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			p := &provider{
				model:    config.CaptureModel{Provider: tc.provider, Model: tc.model, Vision: tc.vision},
				endpoint: "https://example.invalid/inference", key: "fixture-token", nativeJSON: tc.native,
				limits: embed.NewInferenceLimits(1),
			}
			requests := 0
			p.client = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				requests++
				require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
				var body map[string]json.RawMessage
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Contains(t, string(body["response_format"]), "json_schema")
				require.Contains(t, string(body["messages"]), "Source page 2")
				if tc.provider == config.OpenRouterCaptureProvider {
					require.JSONEq(t, `{"allow_fallbacks":false,"data_collection":"deny","require_parameters":true,"zdr":true}`, string(body["provider"]))
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})}
			pages := []Page{{Number: 2, Text: "Synthetic invoice total 125.00"}}
			if tc.vision {
				pages = append(pages, Page{Number: 3, JPEG: []byte{1, 2, 3}})
			}
			got, err := p.Extract(t.Context(), config.CaptureInvoice, pages)
			require.NoError(t, err)
			require.Equal(t, []Field{{Kind: "total", Value: "125.00", Page: 2}}, got.Fields)
			require.Equal(t, 1, requests)
			payload, err := p.payload(config.CaptureOdometer, pages)
			require.NoError(t, err)
			var odometerRequest map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(payload, &odometerRequest))
			require.Contains(t, string(odometerRequest["response_format"]), `"enum":["vehicle","date","odometer","unit"]`)
			if !tc.vision {
				_, err := p.Extract(t.Context(), config.CaptureInvoice, []Page{{Number: 1, JPEG: []byte{1}}})
				require.ErrorIs(t, err, ErrModel)
				require.Equal(t, 1, requests)
			}
			_, err = decodeExtraction(json.RawMessage(`{"fields":[{"kind":"total","value":"125","page":6,"uncertain":false}]}`), config.CaptureInvoice, pages)
			require.ErrorIs(t, err, ErrOutput)
		})
	}
}
