package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

const httpsScheme = "https"

// UserAgent identifies the reader to sites and robots rules.
const UserAgent = "Homebox-Enrichment/1.0"

type busyError struct{}

func (busyError) Error() string   { return "the source is busy" }
func (busyError) Retryable() bool { return true }

// ErrReservation identifies refusals that must propagate even for optional detail calls.
var ErrReservation = errors.New("source reservation refused")

// ErrBusy indicates a retryable provider rate limit.
var ErrBusy = busyError{}

// Requester is the only network capability given to a source adapter.
type Requester interface {
	Do(source string, req *http.Request) (*http.Response, error)
}

// Client enforces outbound policy and accounting on each individual hop.
type Client struct {
	robotsOnly bool
	transport  *http.Transport
	timeout    time.Duration
	maxBody    int64
	guard      Guard
	ledger     Reserver
	options    map[string]map[string]string
	wait       func(context.Context, string) error
}

// TestTransportKey lets integration tests record each hop after validation
// and accounting. Only test binaries consult this context key.
type TestTransportKey struct{}

// NewPublicClient bounds elapsed time and bytes and disables proxy routing.
func NewPublicClient(timeout time.Duration, maxBody int64, g Guard, ledger Reserver, options map[string]map[string]string) *Client {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if maxBody <= 0 {
		maxBody = 8 << 20
	}
	dialer := &net.Dialer{Timeout: timeout, Control: httputil.RejectNonPublicNetwork()}
	return &Client{transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}, timeout: timeout, maxBody: maxBody, guard: g, ledger: ledger, options: options, wait: Wait}
}

// Do checks and sends a source request, returning a bounded in-memory response.
func (c *Client) Do(source string, req *http.Request) (*http.Response, error) {
	return c.do(source, req, nil)
}

type hopCheck func(context.Context, *url.URL) error

func (c *Client) do(source string, req *http.Request, check hopCheck) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(req.Context(), c.timeout)
	defer cancel()
	resp, err := c.follow(ctx, source, req, check, c.robotsOnly)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody))
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

// Stream copies a response into w under the same timeout and hop policy as Do.
// The returned response has a closed body. A zero limit means unlimited.
func (c *Client) Stream(source string, req *http.Request, check hopCheck, w io.Writer, limit int64) (*http.Response, int64, error) {
	ctx, cancel := context.WithTimeout(req.Context(), c.timeout)
	defer cancel()
	resp, err := c.follow(ctx, source, req, check, false)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resp, 0, nil
	}
	// No caller may stream without a bound.
	if limit < 1 || limit > HardFileCeiling {
		limit = HardFileCeiling
	}
	if resp.ContentLength > limit {
		return resp, 0, ErrTooLarge
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit))
	if err == nil && n == limit {
		var extra [1]byte
		if _, e := io.ReadFull(resp.Body, extra[:]); e == nil {
			err = ErrTooLarge
		} else if !errors.Is(e, io.EOF) {
			err = e
		}
	}
	if err == nil && n < resp.ContentLength {
		err = io.ErrUnexpectedEOF
	}
	return resp, n, err
}

func (c *Client) follow(ctx context.Context, source string, req *http.Request, check hopCheck, sameOrigin bool) (*http.Response, error) {
	if offlineResearch {
		return nil, errors.New("offline research fixture")
	}
	var body []byte
	if req.Body != nil {
		defer func() { _ = req.Body.Close() }()
		var err error
		body, err = io.ReadAll(io.LimitReader(req.Body, c.maxBody+1))
		if err != nil || int64(len(body)) > c.maxBody {
			return nil, errors.New("invalid research request body")
		}
	}
	u, method, headers := req.URL, req.Method, req.Header.Clone()
	for hop := 0; hop <= 5; hop++ {
		r, err := c.prepare(ctx, source, method, u, headers, body, check)
		if err != nil {
			return nil, err
		}
		resp, err := c.send(source, r)
		if err != nil {
			return nil, err
		}
		switch resp.StatusCode {
		case 301, 302, 303, 307, 308:
			_ = resp.Body.Close()
			next, err := resp.Location()
			if err != nil {
				return nil, httputil.ErrDestination
			}
			if next.Host != u.Host || next.Scheme != u.Scheme {
				if sameOrigin {
					return nil, ErrRobots
				}
				if !publicRedirect(source, method, body, u, next) {
					return nil, httputil.ErrDestination
				}
				headers = http.Header{}
			}
			if resp.StatusCode <= 303 {
				method = http.MethodGet
				body = nil
			}
			u = next
		case http.StatusTooManyRequests:
			_ = resp.Body.Close()
			return nil, ErrBusy
		default:
			return resp, nil
		}
	}
	return nil, errors.New("too many research redirects")
}

func (c *Client) prepare(ctx context.Context, source, method string, u *url.URL, headers http.Header, body []byte, check hopCheck) (*http.Request, error) {
	if u.User != nil || u.Hostname() == "" || u.Scheme != httpsScheme && u.Scheme != "http" {
		return nil, httputil.ErrDestination
	}
	r, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, httputil.ErrDestination
	}
	r.Header = headers.Clone()
	if ua := r.UserAgent(); ua != "" {
		r.Header.Set("User-Agent", UserAgent+" "+ua)
	} else {
		r.Header.Set("User-Agent", UserAgent)
	}
	if err = c.validate(r, body); err != nil {
		return nil, err
	}
	if check != nil {
		if err = check(ctx, u); err != nil {
			return nil, err
		}
	}
	if err = c.wait(ctx, source); err != nil {
		return nil, err
	}
	return r, nil
}

func (c *Client) validate(r *http.Request, body []byte) error {
	if err := c.guard.Check(r.URL.String()); err != nil {
		return err
	}
	for _, values := range r.Header {
		for _, value := range values {
			if err := c.guard.Check(value); err != nil {
				return err
			}
		}
	}
	if err := c.guard.Check(string(body)); err != nil {
		return err
	}
	// JSON escaping (for example an ampersand encoded as a Unicode escape)
	// can split an identifier on the wire. Check the decoded strings too.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		decoder := json.NewDecoder(bytes.NewReader(body))
		for {
			token, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return errors.New("invalid outbound JSON")
			}
			if value, ok := token.(string); ok {
				if err := c.guard.Check(value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (c *Client) send(source string, r *http.Request) (*http.Response, error) {
	var info SourceInfo
	for _, s := range Catalog() {
		if s.Name == source {
			info = s
			break
		}
	}
	if info.Name == "" || info.Pricing == Unavailable {
		return nil, errors.New("unknown research source")
	}
	var settle func(context.Context, int64, bool)
	price, err := info.Price(c.options[source])
	if err != nil {
		return nil, err
	}
	if info.Pricing == PerCall || price > 0 {
		if c.ledger == nil {
			return nil, fmt.Errorf("%w: %s requires a source ledger", ErrReservation, source)
		}
		settle, err = c.ledger.Reserve(r.Context(), "source", price)
		if err != nil {
			return nil, errors.Join(ErrReservation, err)
		}
	}
	// RoundTrip sends exactly one hop. No automatic redirects, cookies or proxy.
	var transport http.RoundTripper = c.transport
	if testing.Testing() {
		if recorder, ok := r.Context().Value(TestTransportKey{}).(http.RoundTripper); ok {
			transport = recorder
		}
	}
	resp, err := transport.RoundTrip(r)
	if settle != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		settle(ctx, price, resp != nil)
		cancel()
	}
	return resp, err
}

func publicRedirect(source, method string, body []byte, from, to *url.URL) bool {
	return (source == "fetch" || source == "download") && method == http.MethodGet && len(body) == 0 && (from.Scheme != httpsScheme || to.Scheme == httpsScheme)
}
