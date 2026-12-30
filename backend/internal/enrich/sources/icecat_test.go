package sources

import (
	"net/http"
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIcecat_RequestCarriesOnlyGTINLanguageAndUser(t *testing.T) {
	data, err := os.ReadFile("testdata/icecat_product.json")
	require.NoError(t, err)
	ctx := fixtureContext(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Host != "live.icecat.biz" || r.URL.Path != "/api" || r.ContentLength != 0 {
			t.Error("unexpected request")
		}
		requireQuery := url.Values{"GTIN": {"4006381333931"}, "lang": {"en"}, "UserName": {"test user"}}
		if r.URL.RawQuery != requireQuery.Encode() {
			t.Error("unexpected parameters")
		}
		_, _ = w.Write(data)
	})
	got, ok, err := LookupIcecat(ctx, localClient(Guard{}), "test user", "4006381333931")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, IcecatProduct{"Fictional", "Desk lamp", "X10", "Lighting", "Fictional X10 Desk lamp", []string{"4006381333931"}, map[string]string{"Power": "8 W"}, []string{fileURL, "https://files.example.com/guide.pdf"}}, got)
}
func TestIcecat_NotFound(t *testing.T) {
	for _, body := range []string{`{"statusCode":8}`, `{"statusCode":9}`, `{"statusCode":16}`} {
		_, ok, err := LookupIcecat(fixtureContext(t, bodyHandler(body)), localClient(Guard{}), "user", "4006381333931")
		require.NoError(t, err)
		require.False(t, ok)
	}
}
