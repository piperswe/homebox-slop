package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetiredEnrichmentGrants(t *testing.T) {
	data := []string{"name", "notes", "description"}
	require.Equal(t, []string{"name"}, effectiveGrants(FeatureEnrichIdentify, data))
	require.Equal(t, []string{"name", "description"}, effectiveGrants(FeatureEnrichDefault, data))
	require.Equal(t, []string{"name", "notes", "description"}, data)
}
