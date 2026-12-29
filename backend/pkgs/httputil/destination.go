package httputil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"
)

// ErrDestination indicates that the resolved or dialed address violates policy.
var ErrDestination = errors.New("destination denied by network policy")

// DestinationClient pins each dial to a checked resolution of the configured
// origin. Nonempty networks restrict the entire answer set to those ranges.
// Plaintext requires a specifically authorized private or loopback network.
func DestinationClient(endpoint string, networks []string, timeout time.Duration) (*http.Client, error) {
	return destinationClient(endpoint, networks, timeout, net.DefaultResolver.LookupNetIP)
}

type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

func destinationClient(endpoint string, networks []string, timeout time.Duration, lookup lookupFunc) (*http.Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != schemeHTTPS && u.Scheme != schemeHTTP) || timeout <= 0 {
		return nil, ErrDestination
	}
	prefixes := make([]netip.Prefix, 0, len(networks))
	for _, s := range networks {
		p, err := netip.ParsePrefix(s)
		if err != nil || p.Bits() < 1 {
			return nil, ErrDestination
		}
		prefixes = append(prefixes, p)
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == schemeHTTP {
			port = "80"
		}
	}
	client := NewHardenedClient(endpoint, timeout, nil)
	t := client.Transport.(*http.Transport)
	t.Proxy = nil
	t.DisableKeepAlives = true
	t.DialTLSContext = nil
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != net.JoinHostPort(u.Hostname(), port) {
			return nil, ErrDestination
		}
		ips, err := lookup(ctx, "ip", u.Hostname())
		if err != nil || len(ips) == 0 {
			return nil, ErrDestination
		}
		for _, ip := range ips {
			if !allowedPeer(ip, u.Scheme == schemeHTTPS, prefixes) {
				return nil, ErrDestination
			}
		}
		dialer := net.Dialer{Timeout: timeout}
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err != nil {
				continue
			}
			actual, ok := conn.RemoteAddr().(*net.TCPAddr)
			if !ok || actual.AddrPort().Addr().Unmap() != ip.Unmap() {
				_ = conn.Close()
				return nil, ErrDestination
			}
			return conn, nil
		}
		return nil, errors.New("could not reach approved destination")
	}
	client.Transport = originTransport{u.Scheme, u.Host, t}
	return client, nil
}

// Block special-purpose ranges even under an explicit private-network grant.
// In particular, the cloud metadata address in Alibaba's CGNAT range and
// the IPv6 metadata address must not be treated as ordinary LAN services.
var forbidden = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
}

func allowedPeer(ip netip.Addr, tls bool, prefixes []netip.Prefix) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
		return false
	}
	if slices.ContainsFunc(forbidden, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		return false
	}
	local := ip.IsPrivate() || ip.IsLoopback()
	if len(prefixes) == 0 {
		return tls && !local
	}
	return (tls || local) && slices.ContainsFunc(prefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

type originTransport struct {
	scheme, host string
	transport    *http.Transport
}

func (t originTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != t.scheme || req.URL.Host != t.host || req.URL.User != nil || req.Host != "" && req.Host != t.host {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, ErrDestination
	}
	return t.transport.RoundTrip(req)
}
