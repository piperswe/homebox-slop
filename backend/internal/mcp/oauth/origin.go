package oauth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// RequestOrigin resolves the external origin (scheme://host) of r. The OAuth
// router and the MCP endpoint must both use it: tokens are bound to the origin
// seen at authorization time and compared with the one seen on each call.
func RequestOrigin(r *http.Request, baseURL func(*http.Request) string, isSecure func(*http.Request) bool) string {
	if r == nil {
		return ""
	}
	if baseURL != nil {
		if raw := strings.TrimSpace(baseURL(r)); raw != "" {
			origin, _ := httputil.NormalizeOrigin(raw)
			return origin
		}
	}
	scheme := "http"
	if r.TLS != nil || (isSecure != nil && isSecure(r)) {
		scheme = "https"
	}
	return httputil.OriginFromHost(scheme, r.Host)
}

// canonicalResource normalizes only the origin, retaining the escaped path
// exactly as supplied for resource binding.
func canonicalResource(raw string) string {
	if strings.ContainsAny(raw, "?#") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || strings.TrimSpace(raw) != raw {
		return ""
	}
	path := u.EscapedPath()
	_, authorityAndPath, found := strings.Cut(raw, "://")
	slash := strings.IndexByte(authorityAndPath, '/')
	if !found || slash < 0 || authorityAndPath[slash:] != path {
		return ""
	}
	origin, ok := httputil.NormalizeOrigin(u.Scheme + "://" + u.Host)
	if !ok {
		return ""
	}
	return origin + path
}
