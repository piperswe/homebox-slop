package config

import (
	"slices"
	"strings"
)

// DecisionsConf configures the global decision model and its daily limit.
type DecisionsConf struct {
	Provider       string `yaml:"provider"`
	Model          string `yaml:"model"`
	RequestsPerDay int    `yaml:"requests_per_day" conf:"default:60"`
}

// WorkersClef is the native Workers AI model identifier.
const WorkersClef = "@cf/cloudflare/clef-2"

var decisionModels = []CaptureModel{
	{Provider: WorkersAIProvider, Model: WorkersClef, Vision: true},
	{Provider: WorkersAIProvider, Model: "@cf/cloudflare/clef", Vision: true},
	{Provider: WorkersAIProvider, Model: "@cf/cloudflare/clef-flash", Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "cloudflare/clef-2", Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "typesafe/jev-1.16", Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "nvidia/nemotron-3.5-decision-8b"},
}

// TagModel is intentionally independent of chat and document capture models.
func (c DecisionsConf) TagModel() CaptureModel {
	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	name := strings.TrimSpace(c.Model)
	if name == "" {
		name = "cloudflare/clef-2"
		if provider == WorkersAIProvider {
			name = WorkersClef
		}
	}
	for _, m := range decisionModels {
		if m.Provider == provider && m.Model == name {
			return m
		}
	}
	return CaptureModel{}
}

// DecisionEndpoint pairs a known native route with credentials scoped to that provider.
func (c EmbeddingConf) DecisionEndpoint(model CaptureModel) (string, string) {
	if !slices.Contains(decisionModels, model) {
		return "", ""
	}
	if model.Provider == OpenRouterCaptureProvider {
		return "https://openrouter.ai/api/v1/decisions", c.OpenRouterCaptureKey()
	}
	account, key := c.WorkersAICredentials()
	if !workersAIAccountPattern.MatchString(account) {
		return "", ""
	}
	return "https://api.cloudflare.com/client/v4/accounts/" + account + "/ai/run/" + model.Model, key
}
