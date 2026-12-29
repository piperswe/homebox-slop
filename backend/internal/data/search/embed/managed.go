package embed

import (
	"context"
	"net/http"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// ManagedImage retains the provider-specific encoders and validators. The
// caller supplies a closed transport with its own single-attempt admission.
func ManagedImage(provider, endpoint, model string, dimensions int, client *http.Client) JointImageProvider {
	switch provider {
	case config.WorkersAIProvider:
		return &WorkersAIImageProvider{inference: &WorkersAIClient{endpoint: endpoint, model: model, client: client}, dimensions: dimensions}
	case "homebox-gemini":
		return &GeminiImageProvider{managedEndpoint: endpoint, dimensions: dimensions, client: client}
	default:
		return &HTTPImageProvider{endpoint: endpoint, model: model, dimensions: dimensions, client: client}
	}
}

// ManagedRegions uses the same bounded image and coordinate checks as legacy.
func ManagedRegions(workers bool, endpoint, model string, client *http.Client) RegionProvider {
	if workers {
		return &WorkersAIRegionProvider{inference: &WorkersAIClient{endpoint: endpoint, model: model, client: client}}
	}
	return &HTTPRegionProvider{transport: &HTTPImageProvider{endpoint: endpoint, model: model, client: client}}
}

// ManagedContext prevents double admission without dropping background priority.
func ManagedContext(ctx context.Context) context.Context {
	s := inferenceFrom(ctx)
	s.limits = nil
	return context.WithValue(ctx, inferenceContextKey{}, s)
}
