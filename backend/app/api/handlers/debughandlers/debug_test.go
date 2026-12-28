package debughandlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNamedProfile(t *testing.T) {
	mux := http.NewServeMux()
	New(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/heap?debug=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("named profile: %d %s", rec.Code, rec.Body.String())
	}
}
