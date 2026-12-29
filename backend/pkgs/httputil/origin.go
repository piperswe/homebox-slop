package httputil

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// CookieDomain returns an explicit DNS domain when the origin supports one.
// Local names and IP literals use host-only cookies.
func CookieDomain(origin string) string {
	normalized, ok := NormalizeOrigin(origin)
	if !ok {
		return ""
	}
	parsed, err := url.Parse(normalized)
	if err != nil {
		return ""
	}
	hostname := parsed.Hostname()
	localName := strings.TrimSuffix(hostname, ".")
	if !strings.Contains(localName, ".") || strings.HasSuffix(localName, ".localhost") {
		return ""
	}
	if _, err := netip.ParseAddr(localName); err == nil {
		return ""
	}
	return hostname
}

// GetScheme returns "https" if the request arrived over TLS directly, or via a
// trusted proxy whose first X-Forwarded-Proto hop is "https". Otherwise "http".
func GetScheme(r *http.Request, trustProxy bool) string {
	if r != nil && r.TLS != nil {
		return schemeHTTPS
	}
	if r != nil && trustProxy {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
		if strings.EqualFold(strings.TrimSpace(first), schemeHTTPS) {
			return schemeHTTPS
		}
	}
	return schemeHTTP
}

// NormalizeOrigin canonicalizes an HTTP(S) origin string (scheme + host +
// non-default port) with lowercase scheme/host and no trailing slash. It
// rejects embedded userinfo, paths other than "/" or "", queries, and fragments.
func NormalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != schemeHTTP && scheme != schemeHTTPS {
		return "", false
	}
	if u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(trimmed, "#") {
		return "", false
	}
	if u.EscapedPath() != "" && u.EscapedPath() != "/" {
		return "", false
	}
	hostname := originHostname(u)
	if hostname == "" {
		return "", false
	}
	port := u.Port()
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return "", false
		}
		port = strconv.FormatUint(number, 10)
	}
	if (scheme == schemeHTTPS && port == "443") || (scheme == schemeHTTP && port == "80") {
		port = ""
	}
	var host string
	switch {
	case port != "":
		host = net.JoinHostPort(hostname, port)
	case strings.Contains(hostname, ":"):
		host = "[" + hostname + "]"
	default:
		host = hostname
	}
	return scheme + "://" + host, true
}

func originHostname(u *url.URL) string {
	hostname := strings.ToLower(u.Hostname())
	switch {
	case hostname == "" || strings.HasSuffix(u.Host, ":"):
		return ""
	case strings.HasPrefix(u.Host, "["):
		address, err := netip.ParseAddr(hostname)
		if err != nil || !address.Is6() || address.Zone() != "" {
			return ""
		}
		return address.String()
	case strings.HasPrefix(hostname, ".") || strings.Contains(hostname, ".."):
		return ""
	}
	if strings.IndexFunc(hostname, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
	}) >= 0 {
		return ""
	}
	return hostname
}

// OriginFromHost validates an HTTP Host value before forming an origin.
func OriginFromHost(scheme, host string) string {
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "/?#@\\ \t\r\n") {
		return ""
	}
	origin, _ := NormalizeOrigin(scheme + "://" + host)
	return origin
}

// ConfiguredOriginURL adds the request scheme to a bare configured hostname.
// Callers validate the result before use so malformed configuration can fail closed.
func ConfiguredOriginURL(r *http.Request, hostname string, trustProxy bool) string {
	host := strings.TrimSpace(hostname)
	if host != "" && !strings.Contains(host, "://") {
		host = GetScheme(r, trustProxy) + "://" + host
	}
	return host
}

// CanonicalRequestOrigin returns the trusted normalized origin for r.
// When configuredHostname is set, it takes precedence (using GetScheme if it
// omits a scheme). Otherwise it uses GetScheme(r, trustProxy) + "://" + r.Host.
// X-Forwarded-Host is never trusted.
func CanonicalRequestOrigin(r *http.Request, configuredHostname string, trustProxy bool) string {
	host := ConfiguredOriginURL(r, configuredHostname, trustProxy)
	if host != "" {
		origin, _ := NormalizeOrigin(host)
		return origin
	}
	if r == nil {
		return ""
	}
	return OriginFromHost(GetScheme(r, trustProxy), r.Host)
}

// IsSecureRequest reports whether auth cookies set for r should carry the
// Secure attribute: always when explicitSecure is true, when the request
// arrived over HTTPS (directly or via a trusted proxy's first hop), or when
// configuredHostname uses https://.
func IsSecureRequest(r *http.Request, explicitSecure bool, configuredHostname string, trustProxy bool) bool {
	if explicitSecure {
		return true
	}
	if GetScheme(r, trustProxy) == schemeHTTPS {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(configuredHostname)), schemeHTTPS+"://")
}
