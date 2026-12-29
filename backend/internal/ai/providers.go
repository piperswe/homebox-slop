package ai

import (
	"cmp"
	"slices"

	"github.com/maximhq/bifrost/core/schemas"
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
}

// ProviderManifest describes both native connections and custom protocol options.
type ProviderManifest struct {
	Version   int          `json:"version"`
	Providers []Descriptor `json:"providers"`
	Protocols []Descriptor `json:"protocols"`
}

type contract struct {
	label, protocol string
	endpoint        bool
	operations      []string
}

// Only operations tested with the guarded transport may appear here. All
// compatible API-key entries use the same OpenAI wire adapter. Never pass a
// user-defined provider key to Bifrost or enable a provider by name alone.
func reviewedContracts() map[string]contract {
	generic := []string{opList, opEmbed, opRerank, opChat, opResponses}
	return map[string]contract{
		protocolOpenAI:  {"OpenAI", protocolOpenAI, true, generic},
		providerRouter:  {"OpenRouter", protocolOpenAI, false, []string{opList, opEmbed, opRerank, opChat, opDecisions}},
		providerWorkers: {"Workers AI", providerWorkers, false, []string{opEmbed, opRerank, opChat, opDecisions, opImage, opCrossModal, opJoint, opRegions}},
		providerGemini:  {"Gemini via OpenRouter", providerGemini, false, []string{opImage, opCrossModal, opJoint}},
		providerImage:   {"Image encoder", providerImage, true, []string{opImage, opCrossModal, opJoint}},
		providerRegions: {"Region detector", providerRegions, true, []string{opRegions}},
	}
}

// ProviderDescriptors enumerates the linked SDK and independent native adapters.
// The caller supplies collection-specific endpoint and credential grants.
func ProviderDescriptors() ProviderManifest {
	return buildManifest(schemas.StandardProviders, schemas.SupportedBaseProviders, reviewedContracts())
}

func buildManifest(native, bases []schemas.ModelProvider, contracts map[string]contract) ProviderManifest {
	m := ProviderManifest{Version: 1}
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
	d.Fields = []Field{{Key: "name", Type: "text", Label: "Connection name", Required: true, Max: 100}}
	if d.Endpoint {
		d.Fields = append(d.Fields, Field{Key: "endpoint", Type: "url", Label: "Approved endpoint", Required: true})
	}
	if id == providerWorkers {
		d.Fields = append(d.Fields, Field{Key: "account", Type: "text", Label: "Account ID", Required: true, Min: 32, Max: 32})
	}
	d.Fields = append(d.Fields,
		Field{Key: "source", Type: "choice", Label: "Credential source", Required: true, Choices: []string{sourceSecret, sourceHandle}, Default: sourceSecret},
		Field{Key: "handle", Type: "choice", Label: "Deployment credential", Required: true, VisibleWhen: map[string]string{"source": sourceHandle}},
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
