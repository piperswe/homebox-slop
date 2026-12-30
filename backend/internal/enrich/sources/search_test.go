package sources

import (
	"context"

	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type keys map[string]string

func (k keys) Secret(_ context.Context, name string) (string, error) { return k[name], nil }

type recordingRequester struct {
	t      *testing.T
	client *Client
	server *httptest.Server
	url    string
}

func (r recordingRequester) Do(source string, req *http.Request) (*http.Response, error) {
	require.Equal(r.t, r.url, req.URL.String())
	req.URL.Scheme = "http"
	req.URL.Host = r.server.Listener.Addr().String()
	return r.client.Do(source, req)
}
func TestExa(t *testing.T)  { testSearch(t, "exa", NewExa, "https://api.exa.ai/search", 7000) }
func TestKagi(t *testing.T) { testSearch(t, "kagi", NewKagi, "https://kagi.com/api/v1/search", 12000) }
func testSearch(t *testing.T, name string, newBackend func(Requester, Secrets) SearchBackend, endpoint string, cost int64) {
	sample, err := os.ReadFile("testdata/" + name + "_search.json")
	require.NoError(t, err)
	for _, tc := range []struct{ status, limit, want int }{{200, 0, 1}, {200, 23, 10}, {401, 1, 1}, {429, 1, 1}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			expected := fmt.Sprintf(`{"query":"fictional lamp","limit":%d}`, tc.want)
			if name == "exa" {
				expected = fmt.Sprintf(`{"query":"fictional lamp","numResults":%d,"contents":{"highlights":true}}`, tc.want)
			}
			assert.JSONEq(t, expected, string(b))
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "Bearer sample", r.Header.Get("Authorization"))
			assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
			w.WriteHeader(tc.status)
			_, _ = w.Write(sample)
		}))
		t.Cleanup(s.Close)
		c := localClient(Guard{})
		ledger := &fakeLedger{}
		c.ledger = ledger
		backend := newBackend(recordingRequester{t, c, s, endpoint}, keys{name: "sample"})
		hits, err := backend.Search(t.Context(), "fictional lamp", tc.limit)
		require.Equal(t, []int64{cost}, ledger.reserved)
		switch tc.status {
		case 401:
			require.ErrorContains(t, err, name)
			require.ErrorContains(t, err, "key was refused")
		case 429:
			require.ErrorIs(t, err, ErrBusy)
		default:
			require.NoError(t, err)
			require.Len(t, hits, min(2, tc.want))
			require.Equal(t, SearchHit{"Lamp", "https://lamp.test", "Example"}, hits[0])
		}
	}
}
