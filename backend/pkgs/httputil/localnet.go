// Package httputil provides shared HTTP client hardening helpers.
package httputil

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

var ErrNonLocalHTTP = errors.New("refusing insecure http connection to a non-local address")

// RejectNonLocalNetwork returns a net.Dialer Control hook that fails any dial
// whose resolved peer IP does not satisfy isLocal. Checking the resolved
// address blocks hostnames that resolve (or re-resolve) to public addresses
// before credentials are transmitted over plaintext HTTP.
func RejectNonLocalNetwork(isLocal func(net.IP) bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !isLocal(net.IP(ip.AsSlice())) {
			return fmt.Errorf("%w %s: use https", ErrNonLocalHTTP, host)
		}
		return nil
	}
}

// NewHardenedClient returns an *http.Client that disables redirects (so
// Authorization headers and request bodies are never forwarded across redirect
// hops or https->http downgrades) and, for plaintext http URLs, restricts dials
// to addresses matching isLocal while bypassing proxies.
func NewHardenedClient(rawURL string, timeout time.Duration, isLocal func(net.IP) bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if u, err := url.Parse(rawURL); err == nil && u.Scheme == "http" && isLocal != nil {
		dialer := &net.Dialer{
			Timeout:   timeout,
			KeepAlive: 30 * time.Second,
			Control:   RejectNonLocalNetwork(isLocal),
		}
		transport.DialContext = dialer.DialContext
		transport.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// RejectNonPublicNetwork checks the resolved peer at dial time, including
// IPv4-mapped IPv6 and transition addresses.
func RejectNonPublicNetwork() func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		peer, err := netip.ParseAddrPort(address)
		ip := peer.Addr().Unmap()
		if err != nil || !allowedPeer(ip, true, nil) {
			return ErrDestination
		}
		for _, p := range specialUse {
			if p.Contains(ip) {
				return ErrDestination
			}
		}
		return nil
	}
}

var specialUse = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("3fff::/20"), netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("::/96"),
}
