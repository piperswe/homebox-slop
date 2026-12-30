//go:build !enrichtest

package sources

const offlineResearch = false

func fixtureCatalog() []SourceInfo { return nil }

// FixtureSearch is available only to the offline enrichment test build.
func FixtureSearch() SearchBackend { return nil }
