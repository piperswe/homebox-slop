package garageadapter

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

func TestBMWReplay(t *testing.T) {
	consent := BMWConsent{VIN: "XXXXXXXXXXXX00001", ContainerID: "fixture-container", AccessToken: "fixture-access-token"}
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		token       string
		descriptors []string
		payload     string
		status      int
		want        error
	}{
		{"interrupted consent", "", nil, "", 0, ErrConsent},
		{"expired consent", "expired", nil, "", 401, ErrConsent},
		{"broad container", consent.AccessToken, []string{BMWOdometer, "vehicle.location"}, "", 0, ErrConsent},
		{"reconnected", consent.AccessToken, []string{BMWOdometer}, `{"telematicData":{"vehicle.vehicle.travelledDistance":{"value":"8221","unit":"km","timestamp":"2026-12-25T01:00:00Z"}}}`, 200, nil},
		{"unsupported odometer", consent.AccessToken, []string{BMWOdometer}, `{"telematicData":{"vehicle.trip.segment.end.travelledDistance":{"value":"12","unit":"km","timestamp":"2026-12-25T01:00:00Z"}}}`, 200, garage.ErrConnectorSignal},
		{"invalid unit", consent.AccessToken, []string{BMWOdometer}, `{"telematicData":{"vehicle.vehicle.travelledDistance":{"value":"8221","unit":"h","timestamp":"2026-12-25T01:00:00Z"}}}`, 200, garage.ErrConnectorInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.Header.Get("x-version") != "v1" || r.Header.Get("Authorization") != "Bearer "+tc.token {
					t.Error("unexpected request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch r.URL.Path {
				case "/customers/containers/" + consent.ContainerID:
					if tc.status == 401 {
						w.WriteHeader(tc.status)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"containerId": consent.ContainerID, "state": "ACTIVE", "technicalDescriptors": tc.descriptors})
				case "/customers/vehicles/" + consent.VIN + "/telematicData":
					reads.Add(1)
					if r.URL.Query().Get("containerId") != consent.ContainerID {
						t.Error("missing restricted container")
					}
					_, _ = io.WriteString(w, tc.payload)
				default:
					t.Error("unexpected endpoint")
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			budget, err := openBMWBudget(t.Context(), t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { _ = budget.Close() })
			bmw := NewBMW(budget)
			bmw.origin = server.URL
			bmw.now = func() time.Time { return now }
			config := consent
			config.AccessToken = tc.token
			result, err := bmw.Read(t.Context(), config)
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
				if tc.status != 200 {
					require.Zero(t, reads.Load())
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, "8221", result.Value)
			require.Equal(t, now.Add(-time.Hour), result.ObservedAt)
			bmw.now = func() time.Time { return now.Add(time.Hour) }
			replayed, err := bmw.Read(t.Context(), config)
			require.NoError(t, err)
			require.Equal(t, result.SourceKey(), replayed.SourceKey())
		})
	}
}
