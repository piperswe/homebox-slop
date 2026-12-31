package sources

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type musicFixture struct {
	t    *testing.T
	body string
}

func (m musicFixture) Do(name string, req *http.Request) (*http.Response, error) {
	require.Equal(m.t, "musicbrainz", name)
	require.Equal(m.t, "musicbrainz.org", req.URL.Host)
	require.Equal(m.t, "/ws/2/release/", req.URL.Path)
	require.Equal(m.t, "barcode:036000291452", req.URL.Query().Get("query"))
	require.NotEmpty(m.t, req.UserAgent())
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(m.body))}, nil
}
func TestMusicBrainzLookup(t *testing.T) {
	r, ok, err := LookupMusicBrainz(t.Context(), musicFixture{t, `{"releases":[{"id":"5b644535-658e-431e-8a6c-29d81a1f0115","title":"Green Lake","barcode":"036000291452","artist-credit":[{"name":"Aster"}],"label-info":[{"catalog-number":"A001"}]}]}`}, "036000291452")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Green Lake", r.Title)
	require.Equal(t, "Aster", r.Creator)
	require.Equal(t, "A001", r.CatalogNumber)
	_, ok, err = LookupMusicBrainz(t.Context(), musicFixture{t, `{"releases":[]}`}, "036000291452")
	require.NoError(t, err)
	require.False(t, ok)
	_, ok, err = LookupMusicBrainz(context.Background(), nil, "invalid")
	require.NoError(t, err)
	require.False(t, ok)
}
