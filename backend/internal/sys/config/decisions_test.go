package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecisionModels(t *testing.T) {
	var c DecisionsConf
	require.Empty(t, c.TagModels())
	c.Tags.Provider = WorkersAIProvider
	require.Equal(t, WorkersClef, c.TagModels()[0].Model)
	c.Tags.Provider = OpenRouterCaptureProvider
	c.Tags.AllowedModels = "parallel/decisions-fast,cloudflare/clef-2"
	models := c.TagModels()
	require.Len(t, models, 2)
	require.True(t, models[0].Vision)
	require.False(t, models[1].Vision)
	c.Tags.Model = "openai/gpt-4.1"
	require.Empty(t, c.TagModels())
	auth := EmbeddingConf{Provider: "openrouter", APIKey: "private", BaseURL: "https://private-embedding.invalid"}
	_, key := auth.DecisionEndpoint(models[0])
	require.Empty(t, key)
}
