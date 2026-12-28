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
