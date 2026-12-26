package config

import "strings"

const (
	OpenRouterCaptureProvider = "openrouter"
	OpenRouterCaptureEndpoint = "https://openrouter.ai/api/v1/chat/completions"
	CaptureInvoice            = "invoice"
	CaptureOdometer           = "odometer"
)

type GarageCaptureConf struct {
	Invoice        CaptureTaskConf `yaml:"invoice"`
	Odometer       CaptureTaskConf `yaml:"odometer"`
	RequestsPerDay int             `yaml:"requests_per_day" conf:"default:60"`
}

type CaptureTaskConf struct {
	Provider      string `yaml:"provider"`
	Model         string `yaml:"model"`
	AllowedModels string `yaml:"allowed_models"`
}

// CaptureModel describes a native endpoint supporting structured JSON. Its
// image capability is separate from the ability to parse embedded PDF text.
type CaptureModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Vision   bool   `json:"vision"`
}

const (
	defaultOpenRouterCapture = "openai/gpt-4.1-mini"
	defaultWorkersAICapture  = "@cf/google/gemma-4-26b-a4b-it"
	workersAICaptureText     = "@cf/meta/llama-3.3-70b-instruct-fp8-fast"
)

var captureModels = map[string]CaptureModel{
	defaultOpenRouterCapture: {Provider: OpenRouterCaptureProvider, Model: defaultOpenRouterCapture, Vision: true},
	"openai/gpt-4.1":         {Provider: OpenRouterCaptureProvider, Model: "openai/gpt-4.1", Vision: true},
	"openai/gpt-4.1-nano":    {Provider: OpenRouterCaptureProvider, Model: "openai/gpt-4.1-nano", Vision: true},
	defaultWorkersAICapture:  {Provider: WorkersAIProvider, Model: defaultWorkersAICapture, Vision: true},
	workersAICaptureText:     {Provider: WorkersAIProvider, Model: workersAICaptureText},
}

// TaskModels keeps one task's selection and allowlist independent of the
// other task and of the search provider. Unknown models fail closed.
func (c GarageCaptureConf) TaskModels(task string) []CaptureModel {
	var cfg CaptureTaskConf
	switch task {
	case CaptureInvoice:
		cfg = c.Invoice
	case CaptureOdometer:
		cfg = c.Odometer
	default:
		return nil
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider != OpenRouterCaptureProvider && provider != WorkersAIProvider {
		return nil
	}

	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = defaultOpenRouterCapture
		if provider == WorkersAIProvider {
			model = defaultWorkersAICapture
		}
	}
	names := strings.Split(cfg.AllowedModels, ",")
	if strings.TrimSpace(cfg.AllowedModels) == "" {
		names = []string{model}
	}
	foundDefault := false
	seen := make(map[string]bool, len(names))
	out := make([]CaptureModel, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		info, ok := captureModels[name]
		if !ok || info.Provider != provider || (task == CaptureOdometer && !info.Vision) {
			return nil
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		if name == model {
			foundDefault = true
		} else {
			out = append(out, info)
		}
	}
	if !foundDefault {
		return nil
	}
	return append([]CaptureModel{captureModels[model]}, out...)
}

func (c EmbeddingConf) OpenRouterCaptureKey() string {
	if strings.EqualFold(strings.TrimSpace(c.Provider), OpenRouterCaptureProvider) {
		switch strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") {
		case "", "https://openrouter.ai/api/v1", "https://openrouter.ai/api/v1/embeddings":
			if key := strings.TrimSpace(c.APIKey); key != "" {
				return key
			}
		}
	}
	if strings.TrimRight(strings.TrimSpace(c.RobustRerankEndpoint), "/") == OpenRouterRerankEndpoint {
		return strings.TrimSpace(c.RobustRerankAPIKey)
	}
	return ""
}
