package sources

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type recallFixture struct{ t *testing.T }

func (f recallFixture) Do(source string, r *http.Request) (*http.Response, error) {
	require.Equal(f.t, "nhtsa_recalls", source)
	require.Equal(f.t, "https://api.nhtsa.gov/recalls/recallsByVehicle?make=Aster&model=River+Car&modelYear=2024", r.URL.String())
	require.Empty(f.t, r.Header)
	sample := `{"results":[{"NHTSACampaignNumber":"24V000001","Component":"LIGHTS","Summary":"` + strings.Repeat("a", 500) + `"}]}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sample))}, nil
}
func TestGarage_RecallsRequestHasNoVIN(t *testing.T) {
	rows, err := Recalls(t.Context(), recallFixture{t}, "Aster", "River Car", 2024)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Summary, 300)
	for _, year := range []int{0, 1949, 3000} {
		rows, err = Recalls(t.Context(), nil, "Aster", "River Car", year)
		require.NoError(t, err)
		require.Empty(t, rows)
	}
}
