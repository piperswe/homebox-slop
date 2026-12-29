package config

import (
	"strconv"
	"testing"

	"github.com/ardanlabs/conf/v3"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveDetailsPolicy(t *testing.T) {
	for _, optIn := range []bool{false, true} {
		for _, forceLegacy := range []bool{false, true} {
			t.Run("optIn="+strconv.FormatBool(optIn)+"/forceLegacy="+strconv.FormatBool(forceLegacy), func(t *testing.T) {
				t.Setenv("HBOXTEST_ADAPTIVE_ITEM_DETAIL", strconv.FormatBool(optIn))
				t.Setenv("HBOXTEST_FORCE_LEGACY_ITEM_DETAIL", strconv.FormatBool(forceLegacy))
				var c Config
				_, err := conf.Parse("HBOXTEST", &c)
				require.NoError(t, err)
				require.Equal(t, optIn && !forceLegacy, c.AdaptiveDetailsEnabled())
			})
		}
	}
}
