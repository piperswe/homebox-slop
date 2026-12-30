package v1

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const upcHost = "api.upcitemdb.com"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(_ string, r *http.Request) (*http.Response, error) { return f(r) }

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestBarcodeSearchReturnsAvailableProviderResults(t *testing.T) {
	started := make(chan string, 1+len(productlookup.OpenFactsSources))
	release := make(chan struct{})
	client := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		started <- r.URL.Host
		<-release

		status := http.StatusNotFound
		body := ""
		if r.URL.Host == upcHost {
			status = http.StatusOK
			body = `{"code":"OK","items":[{"ean":"1234567890123","title":"Available product"}]}`
		}
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})

	handler := productSearch(config.BarcodeAPIConf{}, client)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := handler(w, r); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)

	type response struct {
		status int
		body   []byte
		err    error
	}
	responseCh := make(chan response, 1)
	go func() {
		resp, err := server.Client().Get(server.URL + "/?productEAN=1234567890123")
		if err != nil {
			responseCh <- response{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		responseCh <- response{status: resp.StatusCode, body: body, err: err}
	}()

	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for count := 0; count < cap(started); count++ {
		select {
		case <-started:
		case <-timer.C:
			close(release)
			<-responseCh
			t.Fatalf("only %d of %d barcode providers started before the first response", count, cap(started))
		}
	}

	time.Sleep(75 * time.Millisecond)
	close(release)
	result := <-responseCh
	if result.err != nil {
		t.Fatalf("barcode search failed after a provider delay: %v", result.err)
	}
	if result.status != http.StatusOK {
		t.Fatalf("expected status 200, got %d", result.status)
	}

	var products []repo.BarcodeProduct
	if err := json.Unmarshal(result.body, &products); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(products) != 1 || products[0].Item.Name != "Available product" {
		t.Fatalf("unexpected products: %+v", products)
	}
}

// TestFetchImageBase64_BlocksInternalDestinations guards against SSRF through the
// barcode image fetch: image URLs come from third-party product data, and a
// redirect or a rebinding hostname must not let the server reach loopback.
func TestBarcodespiderNotFoundAndBlankProviderTokens(t *testing.T) {
	const query = "/?productEAN=036000291452&providers=barcodespider.com"
	res, hosts := runProductSearch(t, config.BarcodeAPIConf{TokenBarcodespider: "  "}, query, stubProductResponses)
	if len(hosts) != 0 || res.Header().Get(productLookupStatusHeader) != lookupNotConfigured {
		t.Fatalf("blank token: requests=%v, headers=%v", hosts, res.Header())
	}
	res, hosts = runProductSearch(t, config.BarcodeAPIConf{TokenBarcodespider: " token "}, query,
		func(string) (int, string) {
			return http.StatusOK, "{\"item_response\":{\"code\":404},\"item_attributes\":{}}"
		})
	if len(hosts) != 1 || res.Code != http.StatusNoContent {
		t.Fatalf("not found: requests=%v, status=%d, body=%s", hosts, res.Code, res.Body)
	}
}

func TestFetchImageBase64RejectsOversizedBody(t *testing.T) {
	originalClient := barcodeImageHTTPClient
	t.Cleanup(func() { barcodeImageHTTPClient = originalClient })
	barcodeImageHTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := strings.NewReader("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 8*1024*1024))
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"image/png"}},
			Body:       io.NopCloser(body),
		}, nil
	})}
	if image, err := fetchImageBase64(t.Context(), "https://images.example.com/example.png"); err == nil || image != "" {
		t.Fatalf("expected oversized image rejection, got %d bytes and error %v", len(image), err)
	}
}

func TestFetchImageBase64_BlocksInternalDestinations(t *testing.T) {
	var hits atomic.Int32
	internal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer internal.Close()

	_, err := fetchImageBase64(context.Background(), internal.URL+"/internal.png")
	if err == nil || !strings.Contains(err.Error(), "blocked by SSRF policy") {
		t.Fatalf("expected SSRF policy error, got %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("loopback server was contacted %d times", n)
	}
}

func TestEnrichBarcodeImagesSharesDeadlineAndKeepsProductMetadata(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	originalClient := barcodeImageHTTPClient
	t.Cleanup(func() { barcodeImageHTTPClient = originalClient })
	var firstDeadline time.Time
	var calls []string
	barcodeImageHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("expected a deadline for cover requests")
		}
		calls = append(calls, r.URL.Path)
		if r.URL.Path == "/first.png" {
			firstDeadline = deadline
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"image/png"}},
				Body:       io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n")),
			}, nil
		}
		if !deadline.Equal(firstDeadline) {
			t.Fatal("cover requests must share one deadline")
		}
		cancel()
		return nil, r.Context().Err()
	})}

	products := []repo.BarcodeProduct{
		{Barcode: "first", ImageURL: "https://example.com/first.png"},
		{Barcode: "slow", ImageURL: "https://example.com/slow.png"},
		{Barcode: "remaining", ImageURL: "https://example.com/remaining.png"},
	}
	enrichBarcodeImages(ctx, products)

	if len(calls) != 2 || calls[1] != "/slow.png" {
		t.Fatalf("expected to stop fetching after cancellation, got %v", calls)
	}
	if products[0].ImageBase64 == "" || products[1].ImageBase64 != "" || products[2].ImageBase64 != "" {
		t.Fatal("expected only the cover fetched before cancellation")
	}
	if products[2].Barcode != "remaining" || products[2].ImageURL == "" {
		t.Fatal("expected product metadata to survive cancellation")
	}
}

// runProductSearch drives the handler against stubbed providers and returns the
// response plus the hosts that were contacted.
func runProductSearch(
	t *testing.T,
	conf config.BarcodeAPIConf,
	target string,
	respond func(host string) (int, string),
) (*httptest.ResponseRecorder, []string) {
	t.Helper()

	var mu sync.Mutex
	hosts := []string{}
	originalImageClient := barcodeImageHTTPClient
	client := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host)
		mu.Unlock()
		status, body := respond(r.URL.Host)
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
	barcodeImageHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host)
		mu.Unlock()
		return nil, errors.New("image host unreachable")
	})}
	t.Cleanup(func() { barcodeImageHTTPClient = originalImageClient })

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if err := productSearch(conf, client)(recorder, request); err != nil {
		t.Fatalf("handler: %v", err)
	}
	slices.Sort(hosts)
	return recorder, hosts
}

func stubProductResponses(host string) (int, string) {
	switch host {
	case upcHost:
		return http.StatusOK, `{"items":[{"title":"UPC product","images":["https://images.example.com/a.jpg"]}]}`
	case "world.openfoodfacts.org":
		return http.StatusOK, `{"status":1,"product":{"product_name":"Food product"}}`
	}
	return http.StatusNotFound, ""
}

func TestBarcodeSearchProviderSelection(t *testing.T) {
	const base = "/?productEAN=036000291452"
	allHosts := []string{
		upcHost, "images.example.com", "world.openbeautyfacts.org",
		"world.openfoodfacts.org", "world.openproductsfacts.org",
	}

	cases := []struct {
		name   string
		query  string
		hosts  []string
		names  []string
		status string
	}{
		{name: "absent parameters keep every provider", hosts: allHosts, names: []string{"UPC product", "Food product"}},
		{
			name:  "selection and order",
			query: "&providers=openfoodfacts.org,upcitemdb.com,openfoodfacts.org&includeImages=false",
			hosts: []string{upcHost, "world.openfoodfacts.org"},
			names: []string{"Food product", "UPC product"},
		},
		{name: "empty list contacts nobody", query: "&providers=", hosts: []string{}},
		{name: "unknown names contact nobody", query: "&providers=example.com", hosts: []string{}},
		{
			name:   "a token provider without a token is reported",
			query:  "&providers=discogs.com",
			hosts:  []string{},
			status: "not-configured",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder, hosts := runProductSearch(t, config.BarcodeAPIConf{}, base+tc.query, stubProductResponses)
			if !slices.Equal(hosts, tc.hosts) {
				t.Fatalf("hosts = %v, want %v", hosts, tc.hosts)
			}
			if got := recorder.Header().Get(productLookupStatusHeader); got != tc.status {
				t.Fatalf("status header = %q, want %q", got, tc.status)
			}
			if len(tc.names) == 0 {
				if recorder.Code != http.StatusNoContent {
					t.Fatalf("status = %d, want 204", recorder.Code)
				}
				return
			}
			var products []repo.BarcodeProduct
			if err := json.Unmarshal(recorder.Body.Bytes(), &products); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			names := make([]string, len(products))
			for i, p := range products {
				names[i] = p.Item.Name
			}
			if !slices.Equal(names, tc.names) {
				t.Fatalf("names = %v, want %v", names, tc.names)
			}
		})
	}
}

func TestBarcodeSearchReportsProviderFailures(t *testing.T) {
	recorder, _ := runProductSearch(t, config.BarcodeAPIConf{}, "/?productEAN=036000291452",
		func(host string) (int, string) {
			switch host {
			case upcHost:
				return http.StatusTooManyRequests, ""
			case "world.openfoodfacts.org":
				return http.StatusInternalServerError, "secret upstream detail"
			case "world.openbeautyfacts.org":
				return http.StatusGatewayTimeout, ""
			}
			return http.StatusNotFound, ""
		})
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	want := "rate-limited,timeout,unavailable"
	if got := recorder.Header().Get(productLookupStatusHeader); got != want {
		t.Fatalf("status header = %q, want %q", got, want)
	}
}
