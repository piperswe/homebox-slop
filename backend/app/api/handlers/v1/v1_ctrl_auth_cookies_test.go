package v1

import (
	"crypto/tls"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSetCookies_SecureFollowsRequestScheme(t *testing.T) {
	cases := []struct {
		name    string
		opts    config.Options
		prepare func(r *http.Request)
		want    bool
	}{
		{name: "plain http", want: false},
		{name: "direct tls", prepare: func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, want: true},
		{
			name:    "trusted proxy https",
			opts:    config.Options{TrustProxy: true},
			prepare: func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") },
			want:    true,
		},
		{
			name:    "untrusted proxy header ignored",
			prepare: func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") },
			want:    false,
		},
		{name: "https hostname configured", opts: config.Options{Hostname: "https://homebox.example"}, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := &V1Controller{config: &config.Config{Options: tc.opts}}
			r := httptest.NewRequest(http.MethodPost, "http://homebox.example/api/v1/users/login", nil)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			w := httptest.NewRecorder()

			ctrl.setCookies(w, r, "token", time.Now().Add(time.Hour), true, "att")

			cookies := w.Result().Cookies()
			if len(cookies) == 0 {
				t.Fatal("no cookies set")
			}
			for _, c := range cookies {
				if c.Secure != tc.want {
					t.Errorf("cookie %s Secure=%v, want %v", c.Name, c.Secure, tc.want)
				}
			}
		})
	}
}

func TestSessionCookieDomainUsesCanonicalOrigin(t *testing.T) {
	for _, tc := range []struct{ host, configured, domain string }{
		{"[2001:db8::1]:7745", "", ""},
		{"127.0.0.1:7745", "", ""},
		{"localhost:7745", "", ""},
		{"dev.localhost.:7745", "", ""},
		{"homebox:7745", "", ""},
		{"homebox:7745", "https://Public.Example", "public.example"},
		{"internal.example:7745", "https://", ""},
		{"direct.example:7745", "", "direct.example"},
	} {
		t.Run(tc.host+"_"+tc.configured, func(t *testing.T) {
			ctrl := &V1Controller{config: &config.Config{Options: config.Options{Hostname: tc.configured}, Web: config.WebConfig{AppBase: "/box/"}}}
			r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/box/api/v1/users/login", nil)
			for _, set := range []bool{true, false} {
				w := httptest.NewRecorder()
				if set {
					ctrl.setCookies(w, r, "token", time.Now().Add(time.Hour), true, "att")
				} else {
					ctrl.unsetCookies(w, r)
				}
				cookies := w.Result().Cookies()
				require.NotEmpty(t, cookies)
				for _, cookie := range cookies {
					require.Equal(t, tc.domain, cookie.Domain)
					require.Equal(t, "/box/", cookie.Path)
				}
			}
		})
	}
}

func TestLocalhostCookieClearAlsoRemovesLegacyDomainCookie(t *testing.T) {
	ctrl := &V1Controller{config: &config.Config{Web: config.WebConfig{AppBase: "/"}}}
	req := httptest.NewRequest(http.MethodPost, "http://localhost:7745/api/v1/users/logout", nil)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	jar.SetCookies(req.URL, []*http.Cookie{{Name: cookieNameToken, Value: "old", Domain: "localhost", Path: "/"}})
	require.Len(t, jar.Cookies(req.URL), 1)
	w := httptest.NewRecorder()
	ctrl.unsetCookies(w, req)
	jar.SetCookies(req.URL, w.Result().Cookies())
	require.Empty(t, jar.Cookies(req.URL))
}
