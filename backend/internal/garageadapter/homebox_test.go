package garageadapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestHomeBoxConnectorWireContract(t *testing.T) {
	token := "hbg_" + strings.Repeat("A", 43)
	stamp := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+token ||
			r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" || r.Header.Get("X-Tenant") != "" {
			t.Error("invalid connector request headers")
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error("invalid connector request body")
		}
		switch r.URL.Path {
		case "/prefix/api/v1/garage/integration/readings":
			if len(payload) != 3 || payload["value"] != "4420" || payload["unit"] != "km" || payload["observedAt"] != stamp.Format(time.RFC3339) {
				t.Error("unexpected reading payload")
			}
		case "/prefix/api/v1/garage/integration/diagnostic-drafts":
			codes, ok := payload["codes"].([]any)
			if len(payload) != 2 || !ok || len(codes) != 1 || codes[0] != "P0133" || payload["observedAt"] != stamp.Format(time.RFC3339) {
				t.Error("unexpected diagnostic payload")
			}
		default:
			t.Error("unexpected connector endpoint")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "duplicate"})
	}))
	defer server.Close()
	home, err := NewHomeBox(server.URL+"/prefix/", token)
	require.NoError(t, err)
	status, err := home.SubmitReading(t.Context(), garage.ConnectorReading{ObservedAt: stamp, Value: "4420", Unit: "km"})
	require.NoError(t, err)
	require.Equal(t, "duplicate", status)
	status, err = home.SubmitStoredCodes(t.Context(), garage.ConnectorDiagnostics{ObservedAt: stamp, Codes: []string{"P0133"}})
	require.NoError(t, err)
	require.Equal(t, "duplicate", status)
	require.EqualValues(t, 2, calls.Load())
}

func TestHomeBoxConnectorRejectsRedirectAndInsecureDestination(t *testing.T) {
	token := "hbg_" + strings.Repeat("A", 43)
	_, err := NewHomeBox("http://homebox.example/", token)
	require.ErrorIs(t, err, ErrSourceConfig)
	_, err = NewHomeBox("https://homebox.example/?access_token=fixture", token)
	require.ErrorIs(t, err, ErrSourceConfig)
	var hits atomic.Int32
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusTeapot)
	}))
	defer redirect.Close()
	home, err := NewHomeBox(redirect.URL, token)
	require.NoError(t, err)
	_, err = home.SubmitReading(t.Context(), garage.ConnectorReading{Value: "42", Unit: "km"})
	require.ErrorContains(t, err, "307")
	require.EqualValues(t, 1, hits.Load())
}

func TestHomeBoxConnectorRejectsMalformedGrant(t *testing.T) {
	for _, grant := range []string{
		"hbg_" + strings.Repeat("!", 43),
		"hbg_" + strings.Repeat("A", 42) + "\n",
		"hbg_" + strings.Repeat("A", 42) + "B",
		"hbg_" + strings.Repeat("A", 44),
		strings.Repeat("A", 43),
	} {
		_, err := NewHomeBox("https://homebox.example", grant)
		require.ErrorIs(t, err, ErrConsent)
	}
	issued, err := garage.NewConnectorSecret()
	require.NoError(t, err)
	_, err = NewHomeBox("https://homebox.example", issued)
	require.NoError(t, err)
}
