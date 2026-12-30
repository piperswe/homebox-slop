//go:build enrichtest

package sources

import (
	"context"
	_ "embed"
	"encoding/json"
)

const offlineResearch = true

//go:embed testdata/search.json
var fixtureHits []byte

type fixtureSearch struct{}

func (fixtureSearch) Name() string      { return "testsearch" }
func (fixtureSearch) CostMicros() int64 { return 0 }
func (fixtureSearch) Search(ctx context.Context, _ string, limit int) ([]SearchHit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var hits []SearchHit
	if err := json.Unmarshal(fixtureHits, &hits); err != nil {
		return nil, err
	}
	return hits[:min(len(hits), max(0, limit))], nil
}

// FixtureSearch is available only to the offline enrichment test build.
func FixtureSearch() SearchBackend { return fixtureSearch{} }
func fixtureCatalog() []SourceInfo {
	return []SourceInfo{{Name: FixtureSearch().Name(), Pricing: Free, PerSecond: 1, Receives: []string{}, Credentials: []string{}}}
}
