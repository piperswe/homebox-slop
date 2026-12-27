package validate

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/nicholas-fedor/shoutrrr/pkg/router"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// maxNotifierRedirects caps redirect hops for outbound delivery, matching net/http's
// default so behavior is unchanged for legitimate redirect chains.
const maxNotifierRedirects = 10

// notifierHTTPTimeout bounds a single notifier delivery.
const notifierHTTPTimeout = 30 * time.Second

// InstallNotifierRedirectGuard hardens http.DefaultClient so redirects made through
// it are re-validated against the notifier SSRF policy on every hop.
//
// This is only a backstop. shoutrrr does not use http.DefaultClient: its services
// build their own clients, and shoutrrr.Send routes through a package-level router
// that never injects one, so a guard installed here never ran on the delivery path.
// SendNotifierMessage is the enforced path — it supplies NotifierHTTPClient, which
// carries the same redirect guard plus a policy-checked dialer. This call remains so
// that any other code reaching for http.DefaultClient is covered too.
func InstallNotifierRedirectGuard(cfg *config.NotifierConf) {
	http.DefaultClient.CheckRedirect = NotifierRedirectGuard(cfg)
}

// SendNotifierMessage validates rawURL against the SSRF policy and, if it passes,
// delivers message through NotifierHTTPClient.
//
// Validation and delivery are deliberately bundled: shoutrrr.Send would otherwise
// send through an unguarded client, so a caller that forgot the validation step —
// or a scheme the initial gate did not cover — would reach the network unchecked.
func SendNotifierMessage(rawURL, message string, cfg *config.NotifierConf) error {
	return SendNotifierMessageContext(context.Background(), rawURL, message, cfg)
}

// SendNotifierMessageContext bounds validation and delivery by one deadline and
// owns all temporary service/transport resources for this one-shot operation.
func SendNotifierMessageContext(parent context.Context, rawURL, message string, cfg *config.NotifierConf) error {
	ctx, cancel := context.WithTimeout(parent, notifierHTTPTimeout)
	defer cancel()
	if err := validateNotifierURL(ctx, rawURL, cfg); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	client := NotifierHTTPClient(cfg)
	defer client.CloseIdleConnections()
	// The HTTP transport may detach a pending dial from an individual request.
	// Tie newly opened sockets to the one-shot delivery budget as well.
	transport := client.Transport.(*http.Transport)
	transport.DialContext = boundedNotifierDial(ctx, transport.DialContext)
	opts := types.SenderOptions{
		HTTPClient: client,
		// Legacy MQTT can create background connections using its own context.
		// Preserve the policy dialer and bind its sockets to this delivery.
		DialContext: boundedNotifierDial(ctx, PolicyDialContext(cfg)),
	}
	sender, err := router.NewWithOptions(nil, opts)
	if err != nil {
		return fmt.Errorf("creating notifier sender: %w", err)
	}
	service, err := sender.Locate(rawURL)
	if err != nil {
		return err
	}
	// Route bypasses the router timeout and does not own the located service.
	// Own it explicitly. For the pinned legacy MQTT service, Close waits for
	// an in-flight Send. Keep cleanup in the same worker so it cannot race a
	// send that starts late; returning on deadline does not abandon cleanup.
	result := make(chan error, 1)
	cleaned := make(chan struct{})
	go func() {
		defer close(cleaned)
		var sendErr error
		if ctx.Err() != nil {
			sendErr = ctx.Err()
		} else if contextual, ok := service.(types.ContextSender); ok {
			sendErr = contextual.SendContext(ctx, message, nil)
		} else {
			sendErr = service.Send(message, nil)
		}
		client.CloseIdleConnections()
		if sendErr != nil {
			sendErr = &types.TargetError{URL: service.GetID(), Index: 0, Err: sendErr}
		}
		// Record the actual send outcome before potentially slow cleanup.
		// If the delivery was accepted, a cleanup timeout must not cause a
		// caller to retry the same notification.
		result <- sendErr
		if closer, ok := service.(io.Closer); ok {
			_ = closer.Close()
		}
	}()
	return waitNotifierDelivery(ctx, result, cleaned)
}

func waitNotifierDelivery(ctx context.Context, result <-chan error, cleaned <-chan struct{}) error {
	select {
	case err := <-result:
		// Usually cleanup finishes before returning. If it is slow, honor
		// the deadline while preserving the already-known delivery outcome.
		select {
		case <-cleaned:
		case <-ctx.Done():
		}
		return err
	case <-ctx.Done():
		// Do not discard a result that was already available when the
		// delivery budget ended (select may choose either ready channel).
		select {
		case err := <-result:
			return err
		default:
			return ctx.Err()
		}
	}
}

// boundedNotifierDial links transport-specific context to the one-shot budget.
// Closing at cancellation also terminates a connection already established by
// a legacy sender. A normally completed send cancels ctx after its cleanup.
func boundedNotifierDial(ctx context.Context, dial types.DialContextFunc) types.DialContextFunc {
	return func(dialCtx context.Context, network, addr string) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		bounded, cancelDial := context.WithCancel(dialCtx)
		defer cancelDial()
		stop := context.AfterFunc(ctx, cancelDial)
		defer stop()
		conn, err := dial(bounded, network, addr)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return nil, err
		}
		context.AfterFunc(ctx, func() { _ = conn.Close() })
		return conn, nil
	}
}

// NotifierHTTPClient returns the HTTP client used to deliver notifications. It
// enforces the SSRF policy at two points the initial URL check cannot cover:
//
//   - CheckRedirect re-validates the target of every redirect hop, so a host that
//     passes the URL gate cannot 30x the request onward to a blocked destination.
//   - DialContext resolves each hostname itself, validates the addresses it got
//     back, and then dials one of those exact addresses. Re-using the validated
//     address instead of letting the transport resolve the name again closes the
//     DNS-rebinding window between validation and connection.
func NotifierHTTPClient(cfg *config.NotifierConf) *http.Client {
	client := &http.Client{
		Timeout:       notifierHTTPTimeout,
		CheckRedirect: NotifierRedirectGuard(cfg),
	}

	// Never inherit HTTP_PROXY/HTTPS_PROXY or an alternate global transport.
	// Connecting to a proxy is not equivalent to validating the destination.
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	dial := dialer.DialContext
	if cfg != nil {
		dial = PolicyDialContext(cfg)
		if cfg.ProxyURL != "" {
			dial = notifierProxyDialContext(cfg)
		}
	}
	client.Transport = &http.Transport{
		DialContext:           dial,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}

	return client
}

// PolicyDialContext returns a dial function that resolves the target hostname
// itself, checks every resolved address against cfg, and then dials one of those
// exact addresses. Dialing the validated address rather than letting the caller
// resolve the name again closes the DNS-rebinding window between validation and
// connection. cfg must be non-nil.
func PolicyDialContext(cfg *config.NotifierConf) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid destination address %q: %w", addr, err)
		}

		ips, err := resolveHostForPolicy(ctx, host, cfg)
		if err != nil {
			return nil, fmt.Errorf("destination %q blocked by SSRF policy: %w", host, err)
		}

		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}

		if lastErr == nil {
			lastErr = fmt.Errorf("no addresses available for %q", host)
		}

		return nil, lastErr
	}
}

// NotifierRedirectGuard returns an http.Client CheckRedirect hook that refuses any
// redirect whose target resolves to an address blocked by cfg, and caps the number
// of hops. Returning a non-nil error aborts the request with that error rather than
// following the redirect, so a blocked hop surfaces as a delivery failure.
func NotifierRedirectGuard(cfg *config.NotifierConf) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxNotifierRedirects {
			return fmt.Errorf("stopped after %d redirects", maxNotifierRedirects)
		}

		// Defensive: with no policy configured, preserve default behavior (only the
		// hop cap above applies) rather than blocking every redirect.
		if cfg == nil {
			return nil
		}

		if err := validateHostAgainstPolicy(req.Context(), req.URL.Hostname(), cfg); err != nil {
			return fmt.Errorf("redirect destination blocked by notifier SSRF policy: %w", err)
		}
		return nil
	}
}
