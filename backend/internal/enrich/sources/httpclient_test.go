package sources

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

func localClient(g Guard) *Client {
	c := NewPublicClient(time.Second, 1<<20, g, nil, nil)
	c.transport.DialContext = (&net.Dialer{}).DialContext
	c.wait = func(context.Context, string) error { return nil }
	return c
}

func get(t *testing.T, c *Client, url string) (string, error) {
	t.Helper()
	r, e := http.NewRequestWithContext(t.Context(), "GET", url, nil)
	require.NoError(t, e)
	resp, e := c.Do("fetch", r)
	if e != nil {
		return "", e
	}
	defer func() { _ = resp.Body.Close() }()
	b, e := io.ReadAll(resp.Body)
	return string(b), e
}

func TestPublicClient_RefusesLoopbackAndPrivate(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	_, e := get(t, NewPublicClient(time.Second, 50, Guard{}, nil, nil), s.URL)
	require.ErrorIs(t, e, httputil.ErrDestination)
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "100.64.0.1", "::", "::ffff:192.168.1.1", "fd00::1", "fe80::1", "224.0.0.1", "169.254.169.254", "192.0.2.1"} {
		require.Error(t, httputil.RejectNonPublicNetwork()("tcp", net.JoinHostPort(ip, "80"), nil))
	}
}

func TestPublicClient_RefusesRedirectToPrivate(t *testing.T) {
	s := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1", http.StatusFound))
	defer s.Close()
	c := localClient(Guard{})
	d := c.transport.DialContext
	c.transport.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
		if strings.HasSuffix(a, ":1") {
			return nil, httputil.RejectNonPublicNetwork()(n, a, nil)
		}
		return d(ctx, n, a)
	}
	_, e := get(t, c, s.URL)
	require.ErrorIs(t, e, httputil.ErrDestination)
}

func TestPublicClient_CapsBody(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != UserAgent {
			t.Error("missing user agent")
		}
		_, _ = fmt.Fprint(w, "abcdef")
	}))
	defer s.Close()
	c := localClient(Guard{})
	c.maxBody = 3
	b, e := get(t, c, s.URL)
	require.NoError(t, e)
	require.Equal(t, "abc", b)
}

func TestWait_SpacesCallsPerSource(t *testing.T) {
	l := newLimits([]SourceInfo{{Name: "a", PerSecond: 20}, {Name: "b", PerSecond: 20}})
	start := time.Now()
	for range 3 {
		require.NoError(t, l.wait(t.Context(), "a"))
	}
	require.GreaterOrEqual(t, time.Since(start), 100*time.Millisecond)
	require.True(t, l["b"].Allow())
}

func TestGuard_OutgoingBytes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { t.Error("sent private bytes") }))
	defer s.Close()
	c := localClient(NewGuard("SN-48213-AB", "", "", "", nil, []string{"photo789"}))
	for _, secret := range []string{"SN%252D48213AB", "photo789"} {
		for i := range 3 {
			r, _ := http.NewRequestWithContext(t.Context(), "POST", s.URL, strings.NewReader([]string{"", "", secret}[i]))
			if i == 0 {
				r.URL.RawQuery = "q=" + secret
			}
			if i == 1 {
				r.Header.Set("X-Test", secret)
			}
			resp, err := c.Do("fetch", r)
			if resp != nil {
				_ = resp.Body.Close()
			}
			require.ErrorIs(t, err, ErrPrivateOutbound)
		}
	}
}

type fakeLedger struct {
	reserved, settled []int64
	refuse            error
}

func (l *fakeLedger) Reserve(_ context.Context, kind string, n int64) (func(context.Context, int64, bool), error) {
	if kind != "source" {
		panic("wrong kind")
	}
	if l.refuse != nil {
		return nil, l.refuse
	}
	l.reserved = append(l.reserved, n)
	return func(ctx context.Context, cost int64, known bool) {
		if known && ctx.Err() == nil {
			l.settled = append(l.settled, cost)
		}
	}, nil
}

func TestPaidHops(t *testing.T) {
	ledger := &fakeLedger{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/two", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer s.Close()
	c := localClient(Guard{})
	c.ledger = ledger
	c.options = map[string]map[string]string{"discogs": {"price_micros": "17"}}
	r, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL, nil)
	resp, err := c.Do("discogs", r)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, ErrBusy)
	require.Equal(t, []int64{17, 17}, ledger.reserved)
	require.Equal(t, ledger.reserved, ledger.settled)
	ledger.refuse = fmt.Errorf("ceiling")
	resp, err = c.Do("discogs", r)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, ledger.refuse)
	for _, s := range []string{"-1", "100000001", "1.0", ""} {
		_, err := SourceInfo{}.Price(map[string]string{"price_micros": s})
		require.Error(t, err)
	}
}

func TestRedirectStripsCredentials(t *testing.T) {
	dest := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Token") != "" || r.Header.Get("Cookie") != "" {
			t.Error("forwarded credentials")
		}
	}))
	defer dest.Close()
	s := httptest.NewServer(http.RedirectHandler(dest.URL, http.StatusFound))
	defer s.Close()
	r, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL, nil)
	for _, k := range []string{"Authorization", "Cookie", "X-Token"} {
		r.Header.Set(k, "secret")
	}
	resp, err := localClient(Guard{}).Do("fetch", r)
	require.NoError(t, err)
	_ = resp.Body.Close()
}

func TestGuard_JSONEscapes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { t.Error("private JSON sent") }))
	defer server.Close()
	client := localClient(NewGuard("SN-48213-AB", "", "", "", nil, nil))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, strings.NewReader(`{"query":"SN\u002648213AB"}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do("fetch", req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, ErrPrivateOutbound)
}
