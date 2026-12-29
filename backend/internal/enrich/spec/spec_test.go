package spec_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestStages_NamesAndOrder(t *testing.T) {
	names := make([]string, 0, 10)
	for _, s := range spec.Stages() {
		names = append(names, string(s))
	}
	require.Equal(t, []string{
		"identify", "record", "documents", "drivers", "purchase",
		"warranty", "value", "cable", "garage", "verify",
	}, names)
}
