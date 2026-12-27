package v1

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseLegacyAssetID(t *testing.T) {
	for _, raw := range []string{"123", "000-123"} {
		id, err := parseLegacyAssetID(raw)
		require.NoError(t, err)
		require.Equal(t, int64(123), id)
	}
	for _, raw := range []string{"", "-1", "0", "000-000", "1--2", "1-", "+1", "foo", "9223372036854775808"} {
		_, err := parseLegacyAssetID(raw)
		require.Error(t, err, raw)
	}
}

type labelDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *labelDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestLabelOperationHasBoundedDeadline(t *testing.T) {
	w := &labelDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodPost, "/label-templates/example/render", nil)
	req, cancel := allowLabelOperation(w, req)
	defer cancel()
	deadline, ok := req.Context().Deadline()
	require.True(t, ok)
	require.WithinDuration(t, time.Now().Add(labelOperationTimeout), deadline, time.Second)
	require.Equal(t, deadline.Add(5*time.Second), w.deadline)
	cancel()
	require.Error(t, req.Context().Err())
}
