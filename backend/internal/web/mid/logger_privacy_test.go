package mid

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestLoggerRecordsRoutePatternWithoutInvitationOrQuerySecrets(t *testing.T) {
	var output bytes.Buffer
	r := chi.NewRouter()
	r.Use(Logger(zerolog.New(&output)))
	r.Post("/groups/invitations/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/invitations/dummy-token?search=private-term", nil))
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Contains(t, output.String(), "/groups/invitations/{id}")
	require.NotContains(t, output.String(), "dummy-token")
	require.NotContains(t, output.String(), "private-term")
}
