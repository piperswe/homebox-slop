package decisions

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestNativeDecisions(t *testing.T) {
	for _, id := range []string{config.WorkersClef, "cloudflare/clef-2", "nvidia/nemotron-3.5-decision-8b"} {
		t.Run(id, func(t *testing.T) {
			workers := id == config.WorkersClef
			provider := "openrouter"
			if workers {
				provider = "cloudflare"
			}
			cfg := config.DecisionsConf{Provider: provider, Model: id}
			model := cfg.TagModel()
			auth := config.EmbeddingConf{Provider: "openrouter", APIKey: "test", WorkersAIAPIKey: "test", WorkersAIAccountID: strings.Repeat("a", 32)}
			c := New(model, auth, nil).(*client)
			var photos [][]byte
			if model.Vision {
				photos = [][]byte{{1}}
			}
			c.http = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "Bearer test", r.Header.Get("Authorization"))
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.NotContains(t, body, "messages")
				require.Contains(t, body["questions"], "t0")
				reply := `{"answers":{"t0":{"type":"noul","noul":0.92,"confidence":0.8}}}`
				if workers {
					require.Equal(t, "/client/v4/accounts/"+auth.WorkersAIAccountID+"/ai/run/"+id, r.URL.Path)
					require.Equal(t, "clef-2", body["model"])
					require.Equal(t, []any{"data:image/jpeg;base64,AQ=="}, body["images"])
					reply = `{"success":true,"result":` + reply + "}"
				} else {
					require.Equal(t, "/api/v1/decisions", r.URL.Path)
					require.NotContains(t, body, "images")
					require.Equal(t, map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}, body["provider"])
					if model.Vision {
						require.Equal(t, []any{"item", map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64,AQ=="}}}, body["state"])
					} else {
						require.Equal(t, "item", body["state"])
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})}
			got, err := c.Score(t.Context(), "item", []string{"tools"}, photos)
			require.NoError(t, err)
			require.Equal(t, []float64{0.92}, got)
		})
	}
}
func TestDecisionFailures(t *testing.T) {
	_, err := scores([]byte(`{"truncated":true,"answers":{"t0":{"type":"noul","noul":1}}}`), 1)
	require.ErrorIs(t, err, ErrProvider)
	for _, v := range []string{`{}`, `{"type":"refusal"}`, `{"type":"noul","noul":null}`, `{"type":"noul","noul":1.1}`, `{"type":"noul","noul":-0.01}`} {
		_, err := scores([]byte(`{"answers":{"t0":`+v+"}}"), 1)
		require.ErrorIs(t, err, ErrProvider)
	}
}

func TestManagedDecisionParity(t *testing.T) {
	for _, workers := range []bool{false, true} {
		m := config.CaptureModel{Provider: "openrouter", Model: "cloudflare/clef-2", Vision: true}
		reply := `{"answers":{"t1":{"type":"noul","noul":0},"t0":{"type":"noul","noul":1}}}`
		if workers {
			m.Provider, m.Model = config.WorkersAIProvider, config.WorkersClef
			reply = `{"success":true,"result":` + reply + "}"
		}
		for _, photos := range [][][]byte{nil, {{1}, {2}}} {
			var want []byte
			legacy := &client{model: m, url: "https://example.com", http: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				want, _ = io.ReadAll(r.Body)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})}}
			paths := []string{"tools", "books"}
			expected, err := legacy.Score(t.Context(), "item", paths, photos)
			require.NoError(t, err)
			managed := Managed(m, func(_ context.Context, body []byte) ([]byte, error) {
				require.JSONEq(t, string(want), string(body))
				return []byte(reply), nil
			})
			got, err := managed.Score(t.Context(), "item", paths, photos)
			require.NoError(t, err)
			require.Equal(t, expected, got)
		}
	}
}

func TestManagedDecisionRejectsInvalidAnswers(t *testing.T) {
	for _, reply := range []string{
		`{"truncated":true,"answers":{"t0":{"type":"noul","noul":1}}}`,
		`{"answers":{"t0":{"type":"noul","noul":1},"t1":{}}}`,
		`{"answers":{"t0":{"type":"noul","noul":0,"noul":1}}}`,
		`{"answers":{"t0":{"type":"noul","noul":null}}}`,
		`{"answers":{"t0":{"type":"noul","noul":1.1}}}`,
		`{"answers":{"t0":{"type":"refusal"}}}`,
	} {
		c := Managed(config.CaptureModel{Provider: "openrouter", Model: "private/model"}, func(context.Context, []byte) ([]byte, error) { return []byte(reply), nil })
		_, err := c.Score(t.Context(), "item", []string{"tag"}, nil)
		require.ErrorIs(t, err, ErrProvider)
	}
}
