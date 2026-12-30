package ai

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestHouseholdDestinations(t *testing.T) {
	gid := uuid.New()
	for _, tc := range []struct{ registration, demo bool }{{true, false}, {false, true}, {false, false}} {
		var cfg config.Config
		cfg.Options.AllowRegistration = tc.registration
		cfg.Demo = tc.demo
		rt := Open(nil, &cfg, nil, nil)
		c := Connection{Provider: protocolOpenAI, Endpoint: "https://example.com/v1", Source: sourceSecret}
		_, err := rt.options.target(gid, c)
		require.NoError(t, err)
		for _, endpoint := range []string{"HTTPS://Example.com/v1", "https://example.com/v1 ", "https://example.com/v 1", "https://example.com:0443", "https://example.com/v1;x=1", "http://example.com", "https://localhost", "https://127.0.0.1", "https://user:key@example.com", "https://example.com/v1?key=secret", "https://example.com:99999", "https://127.1", "https://0x7f000001", "https://example.com/./api", "https://[fe80::1%25en0]"} {
			c.Endpoint = endpoint
			_, err = rt.options.target(gid, c)
			require.Error(t, err, endpoint)
		}
		c.Local = true
		if tc.registration || tc.demo {
			c.Enabled = true
			delayed := route{runtime: rt, connection: c, revision: 1}
			require.ErrorIs(t, delayed.check(t.Context()), ErrPolicy)
		}
		for _, endpoint := range []string{"http://ollama:11434/v1", "http://127.0.0.1:8080", "https://[::1]", "http://192.168.0.3"} {
			c.Endpoint = endpoint
			_, err = rt.options.target(gid, c)
			require.Equal(t, tc.registration || tc.demo, err != nil, endpoint)
		}
		c.Provider = providerRouter
		_, err = rt.options.target(gid, c)
		require.Error(t, err)
	}
}

func TestEnrichmentPriceOnConnection(t *testing.T) {
	c := Connection{Provider: protocolOpenAI, Endpoint: "https://example.com/v1", Source: sourceSecret}
	for _, n := range []int64{-1, 0, 1, 26000, 1 << 20, 1<<20 + 1} {
		c.Prices = map[string]Price{"m": {ImageTokens: &n, InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000)}}
		target, err := (Options{}).target(uuid.New(), c)
		if n < 1 || n > 1<<20 {
			require.ErrorIs(t, err, ErrInvalid)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, c.Prices, target.Prices)
		require.Subset(t, target.Features, EnrichAssignable())
	}
}
