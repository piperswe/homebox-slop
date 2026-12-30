package sources

import (
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFindSnapshot(t *testing.T) {
	sample, err := os.ReadFile("testdata/wayback_available.json")
	require.NoError(t, err)
	ctx := fixtureContext(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "archive.org" || r.URL.Path != "/wayback/available" || r.URL.Query().Get("url") != fileURL {
			t.Error("unexpected request")
		}
		_, _ = w.Write(sample)
	})
	got, ok, err := FindSnapshot(ctx, localClient(Guard{}), fileURL)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, Snapshot{fileURL, "http://web.archive.org/web/20240201120000/" + fileURL, "https://web.archive.org/web/20240201120000id_/" + fileURL, "20240201120000"}, got)
	_, ok, err = FindSnapshot(fixtureContext(t, bodyHandler(`{"archived_snapshots":{}}`)), localClient(Guard{}), fileURL)
	require.NoError(t, err)
	require.False(t, ok)
}
func TestFindSnapshot_BlocksSerial(t *testing.T) {
	ctx := fixtureContext(t, func(http.ResponseWriter, *http.Request) { t.Error("sent serial") })
	_, _, err := FindSnapshot(ctx, localClient(NewGuard("PRIVATE123", "", "", "", nil, nil)), fileURL+"?PRIVATE123")
	require.ErrorIs(t, err, ErrPrivateOutbound)
}
