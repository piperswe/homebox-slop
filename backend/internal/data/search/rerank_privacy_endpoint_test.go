package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestRerankPrivacyTrustedOpenRouterEquivalentEndpoints(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		trusted  bool
	}{
		{config.OpenRouterRerankEndpoint, true},
		{"https://OPENROUTER.AI/api/v1/rerank", true},
		{"HTTPS://openrouter.ai:443/api/v1/rerank", true},
		{"https://openrouter.ai/api/v1/rerank/", true},
		{"https://openrouter.ai./api/v1/rerank", true},
		{"https://openrouter.ai/api/v1/%72erank", true},
		{"https://openrouter.ai.example.test/api/v1/rerank", false},
		{"https://example.test/api/v1/rerank", false},
		{"https://openrouter.ai:8443/api/v1/rerank", false},
		{"http://openrouter.ai/api/v1/rerank", false},
		{"https://openrouter.ai/api/v1/embeddings", false},
		{"https://openrouter.ai/api/v1/rerank?other=1", false},
		{"https://openrouter.ai/api/v1/rerank#fragment", false},
		{"https://openrouter.ai@other.example.test/api/v1/rerank", false},
		{"https://test@openrouter.ai/api/v1/rerank", false},
		{"https://openrouter.ai/api%2Fv1/rerank", false},
		{"https://openrouter.ai/api/v1/rerank//", false},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			client := newRerankClient(config.EmbeddingConf{
				Experimental:            true,
				RobustRerankEndpoint:    tc.endpoint,
				RobustRerankModel:       "synthetic-reranker",
				RobustRerankAllowRemote: true,
				RobustRerankAPIKey:      "synthetic-key",
			})
			require.NotNil(t, client)
			client.client.Transport = rerankRoundTripper(func(r *http.Request) (*http.Response, error) {
				var body rerankRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				if tc.trusted {
					require.Equal(t, &rerankProviderPrivacy{DataCollection: "deny", ZDR: true}, body.Provider)
				} else {
					require.Nil(t, body.Provider)
				}
				rec := httptest.NewRecorder()
				_, _ = rec.WriteString(`{"results":[{"index":0,"relevance_score":0.9}]}`)
				return rec.Result(), nil
			})
			_, err := client.requestScores(context.Background(), "synthetic fixture", []string{"synthetic description"})
			require.NoError(t, err)
		})
	}
}
