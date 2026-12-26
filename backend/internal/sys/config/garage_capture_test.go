package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGarageCaptureModelsAreIndependent(t *testing.T) {
	cfg := GarageCaptureConf{
		Invoice:  CaptureTaskConf{Provider: OpenRouterCaptureProvider, AllowedModels: "openai/gpt-4.1-mini, openai/gpt-4.1"},
		Odometer: CaptureTaskConf{Provider: WorkersAIProvider},
	}
	search := EmbeddingConf{Provider: OpenRouterCaptureProvider, APIKey: "fixture-only", Model: "search-vector-model",
		WorkersAIAccountID: "0123456789abcdef0123456789abcdef", WorkersAIAPIKey: "other-fixture"}
	openBefore, cloudBefore := cfg.TaskModels(CaptureInvoice), cfg.TaskModels(CaptureOdometer)
	require.Len(t, openBefore, 2)
	require.Len(t, cloudBefore, 1)
	require.Equal(t, "fixture-only", search.OpenRouterCaptureKey())
	endpoint, key, err := search.WorkersAICaptureEndpoint(cloudBefore[0])
	require.NoError(t, err)
	require.Contains(t, endpoint, "/ai/v1/chat/completions")
	require.Equal(t, "other-fixture", key)
	cfg.Invoice.Model = "openai/gpt-4.1"
	require.Equal(t, cfg.Invoice.Model, cfg.TaskModels(CaptureInvoice)[0].Model)
	require.Equal(t, cloudBefore, cfg.TaskModels(CaptureOdometer))
	require.Equal(t, "search-vector-model", search.Model)
	cfg.Odometer.Model = workersAICaptureText
	require.Empty(t, cfg.TaskModels(CaptureOdometer))
	cfg.Invoice.AllowedModels = "@cf/google/gemma-4-26b-a4b-it"
	require.Empty(t, cfg.TaskModels(CaptureInvoice))
	_, _, err = search.WorkersAIEndpoint(defaultWorkersAICapture)
	require.Error(t, err)
	search.BaseURL = "https://custom.example.test/embeddings"
	require.Empty(t, search.OpenRouterCaptureKey())
}
