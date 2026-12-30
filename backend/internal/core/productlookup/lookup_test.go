package productlookup

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

type fixture struct{ calls []string }

func (f *fixture) Secret(_ context.Context, name string) (string, error) {
	return "collection-" + name, nil
}

func (f *fixture) Do(name string, r *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, name+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization")+r.Header.Get("token"))
	body := `{"items":[{"title":"Lamp"}]}`
	if name == "discogs" {
		body = `{"results":[{"id":42,"title":"Record"}]}`
		if r.URL.Path == "/releases/42" {
			body = `{"id":42}`
		}
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestLookupCanonicalBarcode(t *testing.T) {
	require.True(t, gtin.Valid("012345678905"))
	require.True(t, gtin.Valid("4006381333931"))
	f := &fixture{}
	cfg := Config{Client: f, Secrets: f, Discogs: "operator", Barcodespider: "operator"}
	for _, code := range []string{"012345678906", "12345", "SN-1234"} {
		require.Empty(t, Lookup(t.Context(), cfg, code, []string{"upcitemdb"}))
	}
	require.Empty(t, f.calls)
	products := Lookup(t.Context(), cfg, "0123 4567 8905", []string{"upcitemdb"})
	require.Len(t, products, 1)
	require.Equal(t, "012345678905", products[0].Barcode)
	require.Contains(t, f.calls[0], "upc=012345678905")
	Lookup(t.Context(), cfg, "012345678905", []string{"discogs", "barcodespider"})
	require.Len(t, f.calls, 4)
	require.Contains(t, f.calls[1], "Discogs token=collection-discogs")
	require.Contains(t, f.calls[2], "/releases/42")
	require.Contains(t, f.calls[3], "collection-barcodespider")
}

func TestLookupBlocksSerial(t *testing.T) {
	g := sources.NewGuard("012345678905", "", "", "", nil, nil)
	c := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if err := g.Check(req.URL.String()); err != nil {
			return nil, err
		}
		t.Fatal("serial reached provider")
		return nil, nil
	})
	_, err := LookupChecked(t.Context(), Config{Client: c}, "012345678905", []string{"upcitemdb"})
	require.ErrorIs(t, err, sources.ErrPrivateOutbound)
}

func TestOperatorFallbackAndDetailRefusal(t *testing.T) {
	f := &fixture{}
	cfg := Config{Client: f, Discogs: "operator", Barcodespider: "operator"}
	_, err := LookupChecked(t.Context(), cfg, "012345678905", []string{"barcodespider", "discogs"})
	require.NoError(t, err)
	require.Len(t, f.calls, 3)
	require.Contains(t, f.calls[0], "operator")
	require.Contains(t, f.calls[1], "Discogs token=operator")
	cfg.Client = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/releases/42" {
			return nil, sources.ErrReservation
		}
		return f.Do("discogs", req)
	})
	_, err = LookupChecked(t.Context(), cfg, "012345678905", []string{"discogs"})
	require.ErrorIs(t, err, sources.ErrReservation)
}
