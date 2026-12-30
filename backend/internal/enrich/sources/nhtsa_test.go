package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidVIN(t *testing.T) {
	require.False(t, ValidVIN("1HGCM82633A00435O"))
	require.True(t, ValidVIN("1ABCX234567890123"))
}

func TestDecodeVIN(t *testing.T) {
	const vin = "1ABCX234567890123"
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Host != "vpic.nhtsa.dot.gov" || r.RequestURI != "/api/vehicles/DecodeVinValues/"+vin+"?format=json" {
			t.Error("unexpected VIN request")
		}
		_, _ = fmt.Fprintf(w, `{"Results":[{"VIN":"%s","Make":"Example","Model":"Lamp","Trim":"%s","FuelTypePrimary":"Electric"}]}`, vin, vin)
	}))
	defer s.Close()
	c := localClient(NewGuard("", "", vin, "", nil, nil))
	c.transport.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	for _, access := range []VINAccess{{false, true, true}, {true, false, true}, {true, true, false}} {
		_, err := DecodeVIN(t.Context(), c, vin, access)
		require.Error(t, err)
	}
	all := VINAccess{true, true, true}
	record, err := DecodeVIN(t.Context(), c, vin, all)
	require.NoError(t, err)
	require.Equal(t, "Example", record.Make)
	require.Equal(t, "Electric", record.FuelType)
	b, err := json.Marshal(record)
	require.NoError(t, err)
	require.NotContains(t, string(b), vin)
	c.guard = NewGuard("X23456", "", vin, "", nil, nil)
	_, err = DecodeVIN(t.Context(), c, vin, all)
	require.ErrorIs(t, err, ErrPrivateOutbound)
	require.Equal(t, int32(1), calls.Load())
}
