//go:build !enrichtest

package sources

import "testing"

func TestNoFixtureSearch(t *testing.T) {
	for _, s := range Catalog() {
		if s.Name == "testsearch" {
			t.Fatal("fixture in production catalog")
		}
	}
	if FixtureSearch() != nil {
		t.Fatal("fixture in production")
	}
}
