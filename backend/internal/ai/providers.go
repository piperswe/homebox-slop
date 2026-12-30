package ai

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	protocolOpenAI  = "openai"
	providerRouter  = "openrouter"
	providerWorkers = "cloudflare"
	providerGemini  = "homebox-gemini"
	providerImage   = "homebox-image"
	providerRegions = "homebox-regions"
	opImage         = "image"
	opCrossModal    = "cross-modal"
	opJoint         = "joint"
	opRegions       = "regions"
	opDecisions     = "decisions"
)

// Field contains presentation and validation metadata, never a current secret.
type Field struct {
	Key         string            `json:"key"`
	Type        string            `json:"type"`
	Label       string            `json:"label"`
	Required    bool              `json:"required"`
	Help        string            `json:"help,omitempty"`
	Choices     []string          `json:"choices,omitempty"`
	Default     string            `json:"default,omitempty"`
	Min         int               `json:"min,omitempty"`
	Max         int               `json:"max,omitempty"`
	VisibleWhen map[string]string `json:"visibleWhen,omitempty"`
	Lock        string            `json:"lock,omitempty"`
}

// Descriptor differentiates SDK presence from an approved transport contract.
type Descriptor struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Protocol   string   `json:"protocol"`
	Custom     bool     `json:"custom"`
	Ready      bool     `json:"ready"`
	Reason     string   `json:"reason,omitempty"`
	Endpoint   bool     `json:"supportsCustomEndpoints"`
	Operations []string `json:"operations"`
	Fields     []Field  `json:"fields"`
	// Models lists the operations of each model the provider documents.
	Models map[string][]string `json:"models,omitempty"`
	// Formats lists the request formats an operation offers besides its default.
	Formats map[string][]string `json:"formats,omitempty"`
}

// ProviderManifest describes both native connections and custom protocol options.
type ProviderManifest struct {
	Version   int          `json:"version"`
	Providers []Descriptor `json:"providers"`
	Protocols []Descriptor `json:"protocols"`
}

// contract is the reviewed description of one transport. Provider behaviour
// belongs here as data. Only this table may name a provider.
type contract struct {
	label, protocol string
	// endpoint permits an owner-supplied base URL. Otherwise origin is fixed.
	endpoint bool
	// origin is the only accepted base URL. "{account}" is the account ID.
	origin string
	// base is the suggested URL for a custom endpoint.
	base       string
	operations []string
	// routes maps an operation to the path after the base URL, with "{model}"
	// for the exact model ID. The default is "/" followed by the operation.
	routes map[string]string
	// formats lists the request formats an operation offers besides its
	// default. A format has its own route and dialect under variant().
	formats map[string][]string
	// translated lists the operations using Bifrost converters. Native
	// exceptions have a dialect. Cross-modal and joint reuse the image codec.
	translated []string
	// extra is merged into every JSON body built by Binding.payload.
	extra map[string]any
	// dialects names the wire format of operations with a native adapter.
	dialects map[string]string
	// requires lists data categories an operation cannot work without.
	requires map[string][]string
	// cost marks a provider whose replies state what the request cost, in
	// US dollars under usage.cost. No other provider's figure is believed.
	cost bool
	// listing is the query that makes the model list complete. A provider
	// that states costs also lists prices, which are read only then.
	listing string
	// models lists what a documented model can do. A model listed here is
	// refused for any other operation. An unlisted model is a manual ID,
	// which only a passing probe can make usable.
	models map[string][]string
}

// supports reports whether the provider's documentation rules a profile out.
func (c contract) supports(p Profile) bool {
	known, ok := c.models[p.Model]
	if !ok {
		return true
	}
	needed := []string{p.Operation}
	if p.CrossModal {
		needed = append(needed, opCrossModal)
	}
	if p.Joint {
		needed = append(needed, opJoint)
	}
	return !slices.ContainsFunc(needed, func(op string) bool { return !slices.Contains(known, op) })
}

func (c contract) route(op string) string {
	if path, ok := c.routes[op]; ok {
		return path
	}
	return "/" + op
}

// variant names an operation in one of its request formats.
func variant(op, format string) string {
	if format == "" {
		return op
	}
	return op + "+" + format
}

// formatNative sends a model its own documented request instead of the
// provider's OpenAI-compatible one.
const formatNative = "native"

// Wire dialects of the native adapters.
const (
	dialectContexts = "workers-contexts"
	dialectInput    = "workers-input"
	dialectMessages = embed.DialectWorkersMessages
	dialectDetect   = embed.DialectWorkersDetect
	dialectRouter   = embed.DialectRouterMultimodal
	dialectHTTP     = embed.DialectHTTP
)

const routeModel = "/run/{model}"

// multimodal is one embedding space for text, images and both together.
var multimodal = []string{opEmbed, opImage, opCrossModal, opJoint}

// Only operations tested with the guarded transport may appear here. All
// compatible API-key entries use the same OpenAI wire adapter. Never pass a
// user-defined provider key to Bifrost or enable a provider by name alone.
var contracts = map[string]contract{
	protocolOpenAI: {
		label: "OpenAI", protocol: protocolOpenAI, endpoint: true, base: "https://api.openai.com/v1",
		operations: []string{opList, opEmbed, opRerank, opChat, opResponses},
		translated: []string{opEmbed, opRerank, opChat, opResponses},
	},
	providerRouter: {
		label: "OpenRouter", protocol: protocolOpenAI, origin: "https://openrouter.ai/api/v1", cost: true,
		// Without this the list has only models that produce text.
		listing:    "output_modalities=all",
		operations: []string{opList, opEmbed, opRerank, opChat, opDecisions, opImage, opCrossModal, opJoint},
		translated: []string{opEmbed, opRerank, opChat, opDecisions},
		extra:      map[string]any{"provider": map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}},
		routes:     map[string]string{opImage: "/" + opEmbed},
		dialects:   map[string]string{opImage: dialectRouter},
		models:     map[string][]string{"google/gemini-embedding-2": multimodal},
	},
	providerWorkers: {
		translated: []string{opEmbed, opChat, opDecisions},
		label:      "Workers AI", protocol: providerWorkers, origin: "https://api.cloudflare.com/client/v4/accounts/{account}/ai",
		operations: []string{opEmbed, opRerank, opChat, opDecisions, opImage, opCrossModal, opJoint, opRegions},
		routes: map[string]string{
			opEmbed: "/v1/" + opEmbed, opChat: "/v1/" + opChat,
			opRerank: routeModel, opDecisions: routeModel, opImage: routeModel, opRegions: routeModel,
			variant(opEmbed, formatNative): routeModel,
		},
		formats: map[string][]string{opEmbed: {formatNative}},
		dialects: map[string]string{
			opRerank: dialectContexts, opImage: dialectMessages, opRegions: dialectDetect,
			variant(opEmbed, formatNative): dialectInput,
		},
		requires: map[string][]string{opRegions: {"name"}},
		models: map[string][]string{
			config.WorkersAIImageModel:      multimodal,
			config.WorkersAIGroundingModel:  {opRegions},
			config.WorkersAIRerankModel:     {opRerank},
			"@cf/baai/bge-reranker-base-v2": {opRerank},
			"@cf/qwen/qwen3-embedding-0.6b": {opEmbed},
		},
	},
	providerGemini: {
		label: "Gemini via OpenRouter", protocol: providerGemini, origin: "https://openrouter.ai/api/v1", cost: true,
		operations: []string{opImage, opCrossModal, opJoint},
		routes:     map[string]string{opImage: "/" + opEmbed},
		dialects:   map[string]string{opImage: dialectRouter},
		models:     map[string][]string{"google/gemini-embedding-2": multimodal},
	},
	providerImage: {
		label: "Image encoder", protocol: providerImage, endpoint: true,
		operations: []string{opImage, opCrossModal, opJoint},
		routes:     map[string]string{opImage: ""},
		dialects:   map[string]string{opImage: dialectHTTP},
	},
	providerRegions: {
		label: "Region detector", protocol: providerRegions, endpoint: true,
		operations: []string{opRegions},
		routes:     map[string]string{opRegions: ""},
		dialects:   map[string]string{opRegions: dialectHTTP},
	},
}

func reviewedContracts() map[string]contract { return maps.Clone(contracts) }

// ProviderDescriptors enumerates the linked SDK and independent native adapters.
// Only adapters with reviewed operations can be configured.
func ProviderDescriptors() ProviderManifest {
	return buildManifest(schemas.StandardProviders, schemas.SupportedBaseProviders, reviewedContracts())
}

func buildManifest(native, bases []schemas.ModelProvider, contracts map[string]contract) ProviderManifest {
	m := ProviderManifest{Version: 2}
	for _, id := range native {
		m.Providers = append(m.Providers, describe(string(id), false, contracts))
	}
	for _, id := range []string{providerGemini, providerImage, providerRegions} {
		m.Providers = append(m.Providers, describe(id, false, contracts))
	}
	for _, id := range bases {
		m.Protocols = append(m.Protocols, describe(string(id), true, contracts))
	}
	for _, list := range [][]Descriptor{m.Providers, m.Protocols} {
		slices.SortFunc(list, func(a, b Descriptor) int { return cmp.Compare(a.ID, b.ID) })
	}
	return m
}

func describe(id string, custom bool, contracts map[string]contract) Descriptor {
	d := Descriptor{ID: id, Name: id, Protocol: id, Custom: custom, Operations: []string{}, Fields: []Field{}}
	c, ok := contracts[id]
	if !ok {
		d.Reason = "unverified_transport"
		switch id {
		case "azure", "bedrock", "vertex", "sagemaker", "bedrock_mantle":
			d.Reason = "specialized_credentials"
		}
		return d
	}
	d.Name, d.Protocol, d.Ready, d.Endpoint, d.Operations = c.label, c.protocol, true, c.endpoint, slices.Clone(c.operations)
	d.Models, d.Formats = c.models, c.formats
	d.Fields = []Field{{Key: "name", Type: "text", Label: "Connection name", Required: true, Max: 100}}
	if d.Endpoint {
		d.Fields = append(d.Fields, Field{Key: "endpoint", Type: "url", Label: "API base URL", Required: true})
	}
	if strings.Contains(c.origin, "{account}") {
		d.Fields = append(d.Fields, Field{Key: "account", Type: "text", Label: "Account ID", Required: true, Min: 32, Max: 32})
	}
	sources := []string{sourceSecret}
	if d.Endpoint {
		sources = append(sources, sourceKeyless)
	}
	d.Fields = append(d.Fields,
		Field{Key: "source", Type: "choice", Label: "Credential source", Required: true, Choices: sources, Default: sourceSecret},
		Field{Key: "apiKey", Type: "secret", Label: "API key", Required: true, VisibleWhen: map[string]string{"source": sourceSecret}, Help: "Stored separately. Enter only when setting or rotating a key."},
		Field{Key: "allow", Type: "multi", Label: "Allowed models"},
		Field{Key: "deny", Type: "multi", Label: "Denied models"},
		Field{Key: "timeout", Type: "number", Label: "Timeout in seconds", Min: 1, Max: 300, Default: "25"},
		Field{Key: "attempts", Type: "number", Label: "Maximum attempts", Min: 1, Max: 3, Default: "1"},
		Field{Key: "concurrency", Type: "number", Label: "Concurrent requests", Min: 1, Max: 8, Default: "1"},
		Field{Key: "enabled", Type: "boolean", Label: "Enabled", Default: "true"},
	)
	return d
}
