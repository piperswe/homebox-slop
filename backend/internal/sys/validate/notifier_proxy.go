package validate

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const notifierProxyHTTPS = "https"

// The explicit operator proxy is trusted infrastructure, not a notifier
// destination. CONNECT uses the checked IP, never the original DNS hostname.
// The HTTP transport retains the original Host and TLS ServerName above this
// tunnel, preserving certificate verification and virtual-host routing.
func notifierProxyDialContext(cfg *config.NotifierConf) func(context.Context, string, string) (net.Conn, error) {
	proxy, err := url.Parse(cfg.ProxyURL)
	if err != nil || proxy.Hostname() == "" || (proxy.Scheme != "http" && proxy.Scheme != notifierProxyHTTPS) ||
		(proxy.Path != "" && proxy.Path != "/") || proxy.RawQuery != "" || proxy.Fragment != "" {
		return func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("invalid notifier CONNECT proxy configuration")
		}
	}
	port := proxy.Port()
	if port == "" {
		port = "80"
		if proxy.Scheme == notifierProxyHTTPS {
			port = "443"
		}
	}
	proxyAddr := net.JoinHostPort(proxy.Hostname(), port)

	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, destinationPort, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := resolveHostForPolicy(ctx, host, cfg)
		if err != nil {
			return nil, fmt.Errorf("notifier proxy destination blocked by SSRF policy: %w", err)
		}
		var lastErr error
		for _, ip := range ips {
			conn, err := connectNotifierProxy(ctx, network, proxy, proxyAddr, net.JoinHostPort(ip.String(), destinationPort))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("notifier proxy destination has no allowed addresses")
		}
		return nil, lastErr
	}
}

type bufferedProxyConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c bufferedProxyConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func connectNotifierProxy(ctx context.Context, network string, proxy *url.URL, proxyAddr, destination string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	raw, err := dialer.DialContext(ctx, network, proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("notifier CONNECT proxy is unreachable: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = raw.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	deadline := time.Now().Add(notifierHTTPTimeout)
	if d, exists := ctx.Deadline(); exists && d.Before(deadline) {
		deadline = d
	}
	if err := raw.SetDeadline(deadline); err != nil {
		return nil, err
	}

	conn := raw
	if proxy.Scheme == notifierProxyHTTPS {
		secure := tls.Client(raw, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, fmt.Errorf("notifier CONNECT proxy TLS failed: %w", err)
		}
		conn = secure
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: destination}, Host: destination, Header: make(http.Header)}
	if proxy.User != nil {
		password, _ := proxy.User.Password()
		credentials := base64.StdEncoding.EncodeToString([]byte(proxy.User.Username() + ":" + password))
		req.Header.Set("Proxy-Authorization", "Basic "+credentials)
	}
	if err := req.Write(conn); err != nil {
		return nil, fmt.Errorf("notifier CONNECT proxy request failed: %w", err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, req) //nolint:bodyclose // CONNECT upgrades to raw tunnel; the connection is closed by transport or deferred on error.
	if err != nil {
		return nil, fmt.Errorf("notifier CONNECT proxy returned an invalid response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("notifier CONNECT proxy refused the tunnel (HTTP %d)", response.StatusCode)
	}
	// CONNECT switches to the tunnel after the headers. Do not drain or close
	// response.Body, which would consume bytes belonging to the destination.
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if !stop() || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	ok = true
	return bufferedProxyConn{Conn: conn, reader: reader}, nil
}
