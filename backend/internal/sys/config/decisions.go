package config

import (
	"slices"
	"strings"
)

// DecisionsConf configures native decision models and their shared daily limit.
type DecisionsConf struct {
	Tags           CaptureTaskConf `yaml:"tags"`
	RequestsPerDay int             `yaml:"requests_per_day" conf:"default:60"`
}

// WorkersClef is the native Workers AI model identifier.
const WorkersClef = "@cf/cloudflare/clef-2"

var decisionModels = []CaptureModel{
	{Provider: WorkersAIProvider, Model: WorkersClef, Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "cloudflare/clef-2", Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "typesafe/jev-1.16", Vision: true},
	{Provider: OpenRouterCaptureProvider, Model: "parallel/decisions-fast"},
}

// TagModels is intentionally independent of chat and document capture models.
func (c DecisionsConf) TagModels() []CaptureModel {
	provider := strings.ToLower(strings.TrimSpace(c.Tags.Provider))
	name := strings.TrimSpace(c.Tags.Model)
	if name == "" {
		name = "cloudflare/clef-2"
		if provider == WorkersAIProvider {
			name = WorkersClef
		}
	}
	names := []string{name}
	if strings.TrimSpace(c.Tags.AllowedModels) != "" {
		names = strings.Split(c.Tags.AllowedModels, ",")
		for i := range names {
			names[i] = strings.TrimSpace(names[i])
		}
		if !slices.Contains(names, name) {
			return nil
		}
		names = append([]string{name}, names...)
	}
	var models []CaptureModel
	for _, id := range names {
		i := slices.IndexFunc(decisionModels, func(m CaptureModel) bool { return m.Provider == provider && m.Model == id })
		if i < 0 {
			return nil
		}
		if !slices.Contains(models, decisionModels[i]) {
			models = append(models, decisionModels[i])
		}
	}
	return models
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
