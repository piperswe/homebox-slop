package stages

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWarranty_Research(t *testing.T) {
	d := warranty()
	require.Equal(t, 16, d.Limits.MaxTurns)
	require.Equal(t, []string{"item_read", "web_search", "page_read", "download"}, d.Tools)
	require.NotContains(t, string(d.Schema), "purchaseDate")
	require.NotContains(t, string(d.Schema), "warrantyExpires")
}
