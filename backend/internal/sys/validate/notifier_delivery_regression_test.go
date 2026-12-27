package validate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/nicholas-fedor/shoutrrr/pkg/router"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestNotifierRedirectUsesRequestDeadline(t *testing.T) {
	original := net.DefaultResolver
	release := make(chan struct{})
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return nil, errors.New("fixture released")
		}
	}}
	defer func() { net.DefaultResolver = original }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://synthetic-notifier.invalid/", nil)
	require.NoError(t, err)
	result := make(chan error, 1)
	go func() { result <- NotifierRedirectGuard(&config.NotifierConf{BlockLocalhost: true})(req, nil) }()
	select {
	case err := <-result:
		close(release)
		require.Error(t, err)
	case <-time.After(2 * time.Second):
		close(release)
		require.Error(t, <-result)
		t.Error("redirect validation did not return after request deadline")
	}
}

func TestNotifierOneShotClosesHTTPConnection(t *testing.T) {
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	}
	server.Start()
	defer server.Close()
	require.NoError(t, SendNotifierMessage("generic+"+server.URL, "synthetic", &config.NotifierConf{}))
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Error("one-shot delivery left its HTTP connection open")
	}
}

func TestNotifierEffectiveDestinationChecks(t *testing.T) {
	cfg := &config.NotifierConf{BlockLocalhost: true}
	blocked := []string{"mqtt:///fixture", "smtp:///?fromAddress=a%40example.invalid&toAddresses=b%40example.invalid", "opsgenie:///synthetic", "signal:///+1234567890/+0987654321", "signal://192.0.2.1:8080/+1234567890/+0987654321?HOST=127.0.0.1", "teams://?host=" + url.QueryEscape("https://127.0.0.1/workflows/synthetic")}
	for i, raw := range blocked {
		t.Run(fmt.Sprint(i), func(t *testing.T) { require.Error(t, ValidateNotifierURL(raw, cfg)) })
	}
	for _, scheme := range []string{"homeassistant", "xmpp", "xmpps"} {
		t.Run(scheme, func(t *testing.T) {
			require.NoError(t, ValidateNotifierURL(scheme+"://127.0.0.1/synthetic", &config.NotifierConf{}))
			require.Error(t, ValidateNotifierURL(scheme+"://127.0.0.1/synthetic", cfg))
		})
	}
	require.NoError(t, ValidateNotifierURL("signalgrid://synthetic@channel/", cfg))
	require.NoError(t, ValidateNotifierURL("signal://192.0.2.1:8080/+1234567890/+0987654321?HOST=192.0.2.2", cfg))
	require.Error(t, ValidateNotifierURL("signal://192.0.2.1:8080/+1234567890/+0987654321?host=192.0.2.2&HOST=192.0.2.3", cfg))
	require.NoError(t, ValidateNotifierURL("teams://?HOST="+url.QueryEscape("https://192.0.2.1/workflows/synthetic"), cfg))
	require.Error(t, ValidateNotifierURL("teams://?host="+url.QueryEscape("https://192.0.2.1/workflows/synthetic")+"&HOST="+url.QueryEscape("https://192.0.2.2/workflows/synthetic"), cfg))
}

// The fixture accepts a TCP connection but sends no SMTP greeting. A short
// caller deadline makes this a deterministic test of the whole delivery budget
// rather than waiting 30 seconds or changing the production timeout.
func TestNotifierSMTPRespectsDeliveryDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	connected := make(chan struct{})
	closed := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(); close(closed) }()
		close(connected)
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var buf [1]byte
		_, _ = conn.Read(buf[:])
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	raw := "smtp://" + listener.Addr().String() + "/?fromAddress=a%40example.invalid&toAddresses=b%40example.invalid&encryption=None&timeout=5s"
	start := time.Now()
	err = SendNotifierMessageContext(ctx, raw, "synthetic", &config.NotifierConf{})
	require.Error(t, err)
	require.Less(t, time.Since(start), time.Second)
	select {
	case <-connected:
	default:
		t.Fatal("fixture never saw a connection")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("SMTP socket was not closed after cancellation")
	}
}

func TestNotifierClassifiedRegistryAndSchema(t *testing.T) {
	sender, err := router.NewWithOptions(nil, types.SenderOptions{})
	require.NoError(t, err)
	require.Len(t, notifierSchemes, len(sender.ListServices()))
	for _, s := range sender.ListServices() {
		require.Contains(t, notifierSchemes, s)
	}
	for _, s := range sender.ListServices() {
		service, err := sender.NewService(s)
		require.NoError(t, err)
		switch s {
		case "logger":
			// Local logger has no network transport.
		case "xmpp", "xmpps", "mqtt", "mqtts", "smtp":
			require.Implements(t, (*types.DialContextSetter)(nil), service)
		default:
			require.Implements(t, (*types.HTTPClientSetter)(nil), service)
		}
		require.NoError(t, Check(struct {
			URL string `validate:"required,shoutrrr"`
		}{s + "://synthetic"}))
	}
}

func TestNotifierBoundedDialClosesEstablishedLegacySocket(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	local, peer := net.Pipe()
	defer func() { _ = peer.Close() }()
	calls := 0
	dial := boundedNotifierDial(ctx, func(_ context.Context, _, _ string) (net.Conn, error) { calls++; return local, nil })
	conn, err := dial(t.Context(), "tcp", "synthetic")
	require.NoError(t, err)
	require.NotNil(t, conn)
	cancel()
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
	var buf [1]byte
	_, err = peer.Read(buf[:])
	require.ErrorIs(t, err, io.EOF)
	_, err = dial(t.Context(), "tcp", "synthetic")
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, calls)
}

func TestNotifierAcceptedDeliverySurvivesCleanupDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	cleaned := make(chan struct{})
	result <- nil
	cancel()
	require.NoError(t, waitNotifierDelivery(ctx, result, cleaned))
	require.ErrorIs(t, waitNotifierDelivery(ctx, result, cleaned), context.Canceled)
}
