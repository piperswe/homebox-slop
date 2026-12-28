package reporting

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreciseCSVNamesValidation(t *testing.T) {
	for _, raw := range []string{
		"null", "true", "{}", `["a",null]`, `[1]`, `[" "]`, `[""]`,
		`["a"] false`, `["\q"]`, `["` + strings.Repeat("x", 256) + `"]`,
		`["` + string([]byte{0xff}) + `"]`, "[" + strings.Repeat(`"x",`, 128) + `"x"]`,
	} {
		_, err := readCSVNames(raw)
		require.Error(t, err, "%q", raw)
	}
	fallback, err := readCSVNames(" ")
	require.NoError(t, err)
	require.Nil(t, fallback)
	empty, err := readCSVNames("[]")
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)
	names := []string{" =Formula\n", "a/b", "a;b", "unusual \"quotes\""}
	encoded, err := writeCSVNames(names)
	require.NoError(t, err)
	actual, err := readCSVNames(encoded)
	require.NoError(t, err)
	require.Equal(t, names, actual)
}
