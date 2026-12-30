package ai

import (
	"net/url"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const deploymentSource = "deployment"

// Feature IDs remain independent of provider and model names.
const (
	FeatureSearch        = "search"
	FeaturePhotos        = "photos"
	FeatureRegions       = "regions"
	FeatureRerank        = "rerank"
	FeatureTags          = "tags"
	FeatureReceipts      = "receipts"
	FeatureReceiptsIndex = "receipts.index"
	FeatureInvoice       = config.CaptureInvoice
	FeatureOdometer      = config.CaptureOdometer
)

// Enrichment features. FeatureEnrichDefault serves every stage that has no
// assignment of its own; a stage only ever sees the classes in its own row.
const (
	FeatureEnrichDefault   = "enrich"
	FeatureEnrichIdentify  = "enrich.identify"
	FeatureEnrichRecord    = "enrich.record"
	FeatureEnrichDocuments = "enrich.documents"
	FeatureEnrichDrivers   = "enrich.drivers"
	FeatureEnrichPurchase  = "enrich.purchase"
	FeatureEnrichWarranty  = "enrich.warranty"
	FeatureEnrichValue     = "enrich.value"
	FeatureEnrichCable     = "enrich.cable"
	FeatureEnrichGarage    = "enrich.garage"
)

// EnrichFeatures lists the nine stage features in graph order.
func EnrichFeatures() []string {
	return []string{FeatureEnrichIdentify, FeatureEnrichRecord, FeatureEnrichDocuments, FeatureEnrichDrivers,
		FeatureEnrichPurchase, FeatureEnrichWarranty, FeatureEnrichValue, FeatureEnrichCable, FeatureEnrichGarage}
}

// EnrichAssignable is every feature a tool-calling model may be bound to.
func EnrichAssignable() []string { return append(EnrichFeatures(), FeatureEnrichDefault) }

func enrichStage(feature string) bool { return slices.Contains(EnrichFeatures(), feature) }

func enrichFeature(feature string) bool {
	return feature == FeatureEnrichDefault || enrichStage(feature)
}

// EnrichTimeout is the shortest connection timeout a tool-calling turn may run with.
const EnrichTimeout = 120

// Deployment is a read-only view. Its credential references are descriptions,
// never permission to use a key.
type Deployment struct {
	MinScore     float64       `json:"minScore"`
	Driver       string        `json:"driver"`
	Experimental bool          `json:"experimental"`
	Recommended  bool          `json:"recommended"`
	Routes       []LegacyRoute `json:"routes"`
	TagLimit     int           `json:"tagLimit"`
	GarageLimit  int           `json:"garageLimit"`
}

// LegacyRoute describes one actual deployment route including capture alternatives.
type LegacyRoute struct {
	RequestDimensions bool    `json:"requestDimensions,omitempty"`
	MinScore          float64 `json:"minScore,omitempty"`
	Feature           string  `json:"feature"`
	Provider          string  `json:"provider"`
	Model             string  `json:"model"`
	Origin            string  `json:"origin"`
	Source            string  `json:"source"`
	Credential        string  `json:"credential"`
	Available         bool    `json:"available"`
	Alternative       bool    `json:"alternative"`
	Vision            bool    `json:"vision"`
	CrossModal        bool    `json:"crossModal"`
	Joint             bool    `json:"joint"`
	Dimensions        int     `json:"dimensions,omitempty"`
	QueryPrefix       string  `json:"queryPrefix,omitempty"`
	BatchSize         int     `json:"batchSize,omitempty"`
}

// LegacySettings resolves existing derived routes without inspecting inventory,
// preparing jobs, copying secrets into a draft, or initializing an SDK client.
func LegacySettings(c *config.Config) Deployment {
	e := c.Search.Embedding
	d := Deployment{MinScore: e.MinScore, Driver: strings.ToLower(strings.TrimSpace(c.Search.Driver)), Routes: []LegacyRoute{},
		TagLimit: dailyLimit(c.Decisions.RequestsPerDay), GarageLimit: dailyLimit(c.Garage.Capture.RequestsPerDay)}
	if d.Driver == "" {
		d.Driver = "database"
	}
	if d.Driver == "embedding" {
		d.Experimental, d.Recommended = e.Experimental, e.RecommendedSearch()
		d.addText(e)
		d.addImages(e)
		d.addRerank(e)
	}
	m := c.Decisions.TagModel()
	if m.Provider != "" {
		endpoint, key := e.DecisionEndpoint(m)
		d.Routes = append(d.Routes, LegacyRoute{Feature: FeatureTags, Provider: m.Provider, Model: m.Model, Vision: m.Vision,
			Source: source(c.Decisions.Model), Origin: origin(endpoint), Credential: nativeSource(m.Provider), Available: key != "" && endpoint != ""})
	}
	for _, task := range []string{FeatureInvoice, FeatureOdometer} {
		for i, model := range c.Garage.Capture.TaskModels(task) {
			endpoint, key := config.OpenRouterCaptureEndpoint, e.OpenRouterCaptureKey()
			if model.Provider == providerWorkers {
				endpoint, key, _ = e.WorkersAICaptureEndpoint(model)
			}
			d.Routes = append(d.Routes, LegacyRoute{Feature: task, Provider: model.Provider, Model: model.Model, Vision: model.Vision, Alternative: i > 0,
				Source: deploymentSource, Origin: origin(endpoint), Credential: nativeSource(model.Provider), Available: key != "" && endpoint != ""})
		}
	}
	return d
}

func dailyLimit(n int) int {
	if n <= 0 {
		return 60
	}
	return min(n, 1000)
}

func source(model string) string {
	if strings.TrimSpace(model) == "" {
		return "default"
	}
	return deploymentSource
}

func nativeSource(provider string) string {
	if provider == providerWorkers {
		return "workers-account-token"
	}
	return "native-openrouter-key"
}

// A legacy path may itself contain a secret. Only expose its origin.
func origin(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (d *Deployment) addText(e config.EmbeddingConf) {
	t, err := embed.EffectiveTextSettings(e)
	r := LegacyRoute{Feature: FeatureSearch, Provider: t.Provider, Model: t.Model, Origin: origin(t.Endpoint), Credential: "embedding-key", Source: source(e.Model),
		RequestDimensions: t.RequestDimensions, MinScore: t.MinScore, Dimensions: t.Dimensions, BatchSize: t.BatchSize, QueryPrefix: t.QueryPrefix, Available: err == nil && t.Available}
	if t.Provider == providerWorkers && e.BaseURL == "" {
		r.Credential = nativeSource(providerWorkers)
	}
	if r.Source == "default" && d.Recommended && e.BaseURL == "" && t.Provider != providerWorkers {
		r.Source = "recommended"
	}
	if e.WithWorkersAITextCredentials().APIKey == "" {
		r.Credential = "none"
	}
	d.Routes = append(d.Routes, r)
}

func (d *Deployment) addRerank(e config.EmbeddingConf) {
	if !e.RobustSearch() {
		return
	}
	c := e.EffectiveRerank()
	r := LegacyRoute{Feature: FeatureRerank, Provider: protocolOpenAI, Model: c.RobustRerankModel, Source: deploymentSource, Credential: "rerank-key", Available: true, Origin: origin(c.RobustRerankEndpoint)}
	switch {
	case c.RobustRerankProvider == providerWorkers:
		r.Provider, r.Credential, r.Model = providerWorkers, nativeSource(providerWorkers), c.WorkersAIRerankerModel()
		endpoint, _, err := c.WorkersAIEndpoint(r.Model)
		r.Available, r.Origin = err == nil && c.RobustRerankAllowRemote, origin(endpoint)
	case c.RobustRerankEndpoint == "":
		return
	case e.RobustRerankEndpoint == "":
		r.Source, r.Provider = "automatic", providerRouter
		if e.RobustRerankAPIKey == "" {
			r.Credential = "embedding-key"
		}
	case c.RobustRerankAPIKey == "":
		r.Credential = "none"
	}
	d.Routes = append(d.Routes, r)
}

func (d *Deployment) addImages(e config.EmbeddingConf) {
	if !e.Experimental || !e.ImageSearch {
		return
	}
	r := LegacyRoute{Feature: FeaturePhotos, Source: deploymentSource, Available: true, Vision: true, CrossModal: e.ImageCrossModal, Joint: e.ImageJoint, Dimensions: e.ImageDimensions}
	switch {
	case e.ImageProvider == providerWorkers:
		r.Provider, r.Model, r.Credential, r.Joint = providerWorkers, config.WorkersAIImageModel, nativeSource(providerWorkers), e.ImageCrossModal
		endpoint, _, err := e.WorkersAIEndpoint(r.Model)
		r.Origin, r.Available = origin(endpoint), err == nil
	case e.ImageEndpoint != "":
		r.Provider, r.Model, r.Credential, r.Origin = providerImage, e.ImageModel, "image-key", origin(e.ImageEndpoint)
		if e.ImageAPIKey == "" {
			r.Credential = "none"
		}
	case e.GeminiEnabled():
		r.Provider, r.Model, r.Credential, r.Origin = providerGemini, "google/gemini-embedding-2", "image-key", "https://openrouter.ai"
		r.Dimensions, r.Joint, r.Source = e.GeminiDimensions, e.ImageCrossModal, "recommended"
		if r.Dimensions == 0 {
			r.Dimensions = 3072
		}
		if strings.TrimSpace(e.ImageAPIKey) == "" {
			r.Credential = "embedding-key"
		}
	default:
		r.Provider, r.Model, r.Credential, r.Source = "local", "histogram", "none", "default"
		r.CrossModal, r.Joint, r.Dimensions = false, false, 144
	}
	d.Routes = append(d.Routes, r)
	if !e.ImageRegions {
		return
	}
	detector := LegacyRoute{Feature: FeatureRegions, Vision: true, Source: deploymentSource, Provider: providerRegions, Origin: origin(e.ImageRegionEndpoint), Model: e.ImageRegionModel, Credential: "region-key", Available: true}
	if e.ImageRegionAPIKey == "" {
		detector.Credential = "none"
	}
	if e.ImageRegionProvider == providerWorkers {
		detector.Provider, detector.Model, detector.Credential = providerWorkers, config.WorkersAIGroundingModel, nativeSource(providerWorkers)
		endpoint, _, err := e.WorkersAIEndpoint(detector.Model)
		detector.Origin, detector.Available = origin(endpoint), err == nil
	} else if e.ImageRegionEndpoint == "" {
		detector.Provider, detector.Model, detector.Source = "local", "geometric", "default"
	}
	d.Routes = append(d.Routes, detector)
}
