package ai

import (
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReceiptEmbeddingMeter(t *testing.T) {
	var calls atomic.Int32
	_, b := providerFixture(t, opEmbed, FeatureReceiptsIndex, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
		}
		_, _ = fmt.Fprint(w, `{"usage":{"prompt_tokens":7,"total_tokens":7},"data":[{"index":0,"embedding":[1,0]}]}`)
	}, func(g *Target, d *Settings) {
		g.Features = []string{FeatureReceiptsIndex}
		g.Data = []string{FeatureReceipts, fieldQuery}
		d.Profiles = testDraft().Profiles
		d.Profiles[0].Model = "m"
		tokenPrice(g, 1000000, 0)
	})
	b.connection.Attempts = 2
	m := &recordingMeter{refusal: errors.New("stop")}
	_, err := b.Text().EmbedQuery(WithMeter(t.Context(), m), "test")
	require.ErrorIs(t, err, m.refusal)
	require.Zero(t, calls.Load())
	m = new(recordingMeter)
	_, err = b.Text().EmbedQuery(WithMeter(t.Context(), m), "test")
	require.NoError(t, err)
	require.Len(t, m.begins, 2)
	require.Len(t, m.settlements, 2)
	other := b
	other.target.Endpoint += "/other"
	require.NotEqual(t, b.VectorKey(), other.VectorKey())
}
