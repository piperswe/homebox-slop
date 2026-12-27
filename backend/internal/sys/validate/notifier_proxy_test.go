package validate_test

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func TestNotifierExplicitProxyPinsDestination(t *testing.T) {
	var connects atomic.Int32
	connectTarget := make(chan string, 1)
	originHost := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connects.Add(1)
		if r.Method != http.MethodConnect {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		connectTarget <- r.Host
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil { return }
		defer conn.Close()
		_, _ = fmt.Fprint(rw, "HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = rw.Flush()
		request, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil { return }
		originHost <- request.Host
		_, _ = fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
	}))
	defer proxy.Close()

	// The loopback proxy is intentionally outside the allowed destination
	// network. The proxy is operator-selected; its tunnel target must still
	// satisfy the notifier destination policy.
	cfg := &config.NotifierConf{ProxyURL: proxy.URL, AllowNets: []string{"192.0.2.10/32"}}
	client := validate.NotifierHTTPClient(cfg)
	response, err := client.Get("http://192.0.2.10:8080/hook") //nolint:noctx // disposable local proxy only
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "192.0.2.10:8080", <-connectTarget)
	require.Equal(t, "192.0.2.10:8080", <-originHost)
	_, err = client.Get("http://127.0.0.1:9/blocked") //nolint:noctx // policy refuses before network
	require.Error(t, err)
	require.Equal(t, int32(1), connects.Load())
}

func TestNotifierTransportDoesNotInheritEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	client := validate.NotifierHTTPClient(&config.NotifierConf{})
	transport, ok := client.Transport.(*http.Transport)
	require.True(t, ok)
	require.Nil(t, transport.Proxy)
	victimURL, victimHits := startVictim(t)
	response, err := client.Get(victimURL) //nolint:noctx // disposable direct loopback server
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, int32(1), victimHits())
}
