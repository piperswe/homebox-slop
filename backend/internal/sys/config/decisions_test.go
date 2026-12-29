package config

import (
	"testing"

	"github.com/ardanlabs/conf/v3"
	"github.com/stretchr/testify/require"
)

func TestDecisionModels(t *testing.T) {
	var cfg Config
	t.Setenv("TESTTAG_DECISIONS_PROVIDER", "openrouter")
	t.Setenv("TESTTAG_DECISIONS_MODEL", "nvidia/nemotron-3.5-decision-8b")
	_, err := conf.Parse("TESTTAG", &cfg)
	require.NoError(t, err)
	c := cfg.Decisions
	require.Equal(t, "nvidia/nemotron-3.5-decision-8b", c.TagModel().Model)
	require.False(t, c.TagModel().Vision)
	c.Model = ""
	model := c.TagModel()
	require.True(t, model.Vision)
	c.Provider = WorkersAIProvider
	require.Equal(t, WorkersClef, c.TagModel().Model)
	c.Model = "openai/gpt-4.1"
	require.Empty(t, c.TagModel())
	auth := EmbeddingConf{Provider: "openrouter", APIKey: "private", BaseURL: "https://private-embedding.invalid"}
	_, key := auth.DecisionEndpoint(model)
	require.Empty(t, key)
}
