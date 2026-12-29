package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetiredItemDetailSettings(t *testing.T) {
	t.Setenv("HBOX_FORCE_LEGACY_ITEM_DETAIL", "obsolete")
	t.Setenv("HBOX_ADAPTIVE_ITEM_DETAIL", "obsolete")
	// Invalid booleans would fail startup if either setting were still parsed.
	_, err := New("test", "test")
	require.NoError(t, err)
}
