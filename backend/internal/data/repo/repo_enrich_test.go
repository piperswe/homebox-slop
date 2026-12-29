package repo

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnrichRepository_Registered(t *testing.T) {
	require.NotNil(t, tRepos.Enrich)
	require.Same(t, tClient, tRepos.Enrich.db)
}
