package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestLegacyDrivers(t *testing.T) {
	var c config.Config
	const secret = "NEVER-REVEAL"
	e := &c.Search.Embedding
	e.Provider, e.APIKey = providerRouter, secret
	for _, driver := range []string{"database", "meilisearch", "embedding"} {
		c.Search.Driver = driver
		c.Decisions = config.DecisionsConf{}
		d := LegacySettings(&c)
		require.Equal(t, driver, d.Driver)
		require.Equal(t, 60, d.TagLimit)
		if driver == "embedding" {
			require.Len(t, d.Routes, 1)
			require.Equal(t, "qwen/qwen3-embedding-8b", d.Routes[0].Model)
			require.NotEmpty(t, d.Routes[0].QueryPrefix)
			require.True(t, d.Routes[0].RequestDimensions)
		} else {
			require.Empty(t, d.Routes)
		}
		c.Decisions.Provider = providerRouter
		d = LegacySettings(&c)
		r := d.Routes[len(d.Routes)-1]
		require.True(t, r.Vision && r.Available)
		require.Equal(t, "cloudflare/clef-2", r.Model)
		c.Decisions.Model = "nvidia/nemotron-3.5-decision-8b"
		d = LegacySettings(&c)
		require.False(t, d.Routes[len(d.Routes)-1].Vision)
	}
	e.Experimental, e.ImageSearch, e.ImageCrossModal, e.ImageAllowRemote = true, true, true, true
	c.Garage.Capture.Invoice = config.CaptureTaskConf{Provider: providerRouter, AllowedModels: "openai/gpt-4.1,openai/gpt-4.1-mini"}
	c.Garage.Capture.Odometer = config.CaptureTaskConf{Provider: providerWorkers}
	d := LegacySettings(&c)
	require.Len(t, d.Routes, 7)
	require.Equal(t, "openai/text-embedding-3-large", d.Routes[0].Model)
	require.Equal(t, providerGemini, d.Routes[1].Provider)
	require.True(t, d.Routes[1].Joint)
	require.Equal(t, "automatic", d.Routes[2].Source)
	require.Equal(t, config.OpenRouterRerankModel, d.Routes[2].Model)
	require.Equal(t, FeatureInvoice, d.Routes[4].Feature)
	require.True(t, d.Routes[5].Alternative)
	require.False(t, d.Routes[6].Available)
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	require.NotContains(t, string(raw), secret)
	e.BaseURL = "https://example.invalid/" + secret
	d = LegacySettings(&c)
	require.Equal(t, "https://example.invalid", d.Routes[0].Origin)
	require.Equal(t, "local", d.Routes[1].Provider)
	require.Equal(t, FeatureTags, d.Routes[2].Feature)
	require.False(t, d.Routes[2].Available)
	require.False(t, d.Routes[3].Available)
	raw, err = json.Marshal(d)
	require.NoError(t, err)
	require.NotContains(t, string(raw), secret)
}

func TestLegacyWorkersRoutes(t *testing.T) {
	var c config.Config
	c.Search.Driver = "embedding"
	c.Search.Embedding = config.EmbeddingConf{
		Provider: providerWorkers, WorkersAIAccountID: strings.Repeat("a", 32), WorkersAIAPIKey: "worker-secret",
		Experimental: true, ImageSearch: true, ImageProvider: providerWorkers, ImageAllowRemote: true,
		ImageRegions: true, ImageRegionProvider: providerWorkers, RobustRerankProvider: providerWorkers, RobustRerankAllowRemote: true,
	}
	c.Decisions.Provider = providerWorkers
	c.Garage.Capture.Invoice.Provider = providerWorkers
	c.Garage.Capture.Odometer.Provider = providerWorkers
	d := LegacySettings(&c)
	require.Len(t, d.Routes, 7)
	for _, r := range d.Routes {
		require.True(t, r.Available)
		require.Equal(t, "https://api.cloudflare.com", r.Origin)
		require.Equal(t, providerWorkers, r.Provider)
		require.Equal(t, "workers-account-token", r.Credential)
	}
	require.Equal(t, config.WorkersAIImageModel, d.Routes[1].Model)
	require.Equal(t, config.WorkersAIGroundingModel, d.Routes[2].Model)
	require.Equal(t, config.WorkersClef, d.Routes[4].Model)
}

func TestNativeEmbeddingMigration(t *testing.T) {
	var cfg config.Config
	cfg.Search.Driver = embeddingDriver
	cfg.Search.Embedding = config.EmbeddingConf{Provider: "openai", Model: "text-embedding-3-small", APIKey: "fake"}
	d := LegacySettings(&cfg)
	require.Len(t, d.Routes, 1)
	r := d.Routes[0]
	require.False(t, r.RequestDimensions)
	require.InDelta(t, 0.30, r.MinScore, 1e-8)
	rt := NewRuntime(NewStore(nil, Options{}), nil)
	rt.deployment = d
	rt.legacyEndpoints = legacyEndpoints(&cfg, d)
	s, blocked := rt.Migration(Scope{Group: uuid.New()})
	require.NotEmpty(t, blocked)
	require.Empty(t, s.Profiles)
	// Keyed deployments must not expose their key in the migration preview,
	// but the exact same vector contract can still reuse existing rows.
	req, _ := requirement(FeatureSearch)
	b := Binding{route: route{runtime: rt, target: template(protocolOpenAI), profile: Profile{Operation: opEmbed, Model: r.Model, Dimensions: r.Dimensions, OmitDimensions: true, QueryPrefix: r.QueryPrefix}}, data: rt.legacyData(r, req)}
	require.True(t, b.matchesLegacyText())
	b.data = b.data[:1]
	require.False(t, b.matchesLegacyText())
}

func TestPrivateHTTPSMigration(t *testing.T) {
	var cfg config.Config
	cfg.Search.Driver = embeddingDriver
	cfg.Search.Embedding = config.EmbeddingConf{Provider: protocolOpenAI, Model: "local", BaseURL: "https://192.168.1.2/v1", Dimensions: 2}
	rt := Open(nil, &cfg, nil, nil)
	settings, blocked := rt.Migration(Scope{Group: uuid.New()})
	require.Empty(t, blocked)
	require.Len(t, settings.Connections, 1)
	require.True(t, settings.Connections[0].Local)
}
