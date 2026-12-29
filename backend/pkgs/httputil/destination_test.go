package httputil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDestinationRules(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::ffff:127.0.0.1", "192.168.0.1", "fd01::1", "10.0.0.4", "::1"} {
		require.False(t, allowedPeer(netip.MustParseAddr(address), true, nil))
	}
	for _, address := range []string{"169.254.169.254", "::ffff:169.254.169.254", "fe80::1", "fd00:ec2::254", "100.100.100.200", "168.63.129.16", "::", "0.0.0.0", "224.0.0.1"} {
		ip := netip.MustParseAddr(address)
		require.False(t, allowedPeer(ip, true, []netip.Prefix{netip.PrefixFrom(ip, ip.BitLen())}))
	}
	require.True(t, allowedPeer(netip.MustParseAddr("10.0.0.6"), false, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}))
	require.False(t, allowedPeer(netip.MustParseAddr("1.1.1.1"), false, nil))
	require.True(t, allowedPeer(netip.MustParseAddr("1.1.1.1"), true, nil))
}

func TestDestinationRechecksEveryAnswer(t *testing.T) {
	var sent, leaked atomic.Int32
	forbiddenServer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked.Add(1) }))
	defer forbiddenServer.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		http.Redirect(w, r, forbiddenServer.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	endpoint := strings.Replace(server.URL, "127.0.0.1", "test.invalid", 1)
	var seen atomic.Int32
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		ips := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
		if seen.Add(1) > 1 {
			ips = append(ips, netip.MustParseAddr("169.254.169.254"))
		}
		return ips, nil
	}
	client, err := destinationClient(endpoint, []string{"127.0.0.1/32"}, time.Second, lookup)
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer fixture")
	resp, err := client.Do(request)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, 307, resp.StatusCode)
	for _, target := range []string{endpoint, forbiddenServer.URL} {
		res, err := client.Get(target)
		if res != nil {
			_ = res.Body.Close()
		}
		require.ErrorIs(t, err, ErrDestination)
	}
	require.Equal(t, int32(1), sent.Load())
	require.Zero(t, leaked.Load())
}
