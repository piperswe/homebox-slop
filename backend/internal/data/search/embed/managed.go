package embed

import (
	"context"
	"net/http"
)

// Wire dialects of the managed native adapters.
const (
	DialectWorkersMessages  = "workers-messages"
	DialectWorkersDetect    = "workers-detect"
	DialectRouterMultimodal = "openrouter-multimodal"
	DialectHTTP             = "http"
)

// ManagedImage retains the dialect-specific encoders and validators. The
// supplied client must provide policy, credentials and destination checks.
func ManagedImage(dialect, endpoint, model string, dimensions int, client *http.Client) JointImageProvider {
	switch dialect {
	case DialectWorkersMessages:
		return &WorkersAIImageProvider{inference: &WorkersAIClient{endpoint: endpoint, model: model, client: client, managed: true}, dimensions: dimensions}
	case DialectRouterMultimodal:
		return &GeminiImageProvider{managedEndpoint: endpoint, model: model, dimensions: dimensions, client: client}
	default:
		return &HTTPImageProvider{endpoint: endpoint, model: model, dimensions: dimensions, client: client}
	}
}

// ManagedRegions uses the same bounded image and coordinate checks as legacy.
func ManagedRegions(dialect, endpoint, model string, client *http.Client) RegionProvider {
	if dialect == DialectWorkersDetect {
		return &WorkersAIRegionProvider{inference: &WorkersAIClient{endpoint: endpoint, model: model, client: client, managed: true}}
	}
	return &HTTPRegionProvider{transport: &HTTPImageProvider{endpoint: endpoint, model: model, client: client}}
}

// ManagedContext prevents double admission without dropping background priority.
func ManagedContext(ctx context.Context) context.Context {
	s := inferenceFrom(ctx)
	s.limits = nil
	return context.WithValue(ctx, inferenceContextKey{}, s)
}
