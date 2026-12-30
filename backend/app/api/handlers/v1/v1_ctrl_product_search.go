package v1

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

const (
	barcodeHTTPTimeoutSec = 10
	schemeHTTPS           = "https"
)

// productLookupStatusHeader carries coarse failure codes for the providers that
// could not answer, so a client can tell "no such product" from "lookup
// incomplete". It never names a provider or repeats an upstream error.
const productLookupStatusHeader = "X-Product-Lookup-Status"

const lookupNotConfigured = "not-configured"

// barcodeImageMaxRedirects caps redirect hops when fetching a product image.
const barcodeImageMaxRedirects = 5

// barcodeImagePolicy is the destination policy for product image fetches. Image
// URLs come from third-party product databases (UPCItemDB lists arbitrary
// retailer URLs), so they are untrusted: block every non-public range.
var barcodeImagePolicy = &config.NotifierConf{
	BlockLocalhost:     true,
	BlockLocalNets:     true,
	BlockBogonNets:     true,
	BlockCloudMetadata: true,
	Dns64Nets:          []string{"64:ff9b::/96", "64:ff9b:1::/48"},
}

// barcodeImageHTTPClient fetches product images. Its dialer resolves each host,
// rejects non-public addresses, and dials the address it validated, so neither
// the initial URL, a redirect hop, nor a DNS-rebinding host can reach internal
// services. Redirects must also stay on HTTPS.
var barcodeImageHTTPClient = newBarcodeImageHTTPClient()

func newBarcodeImageHTTPClient() *http.Client {
	client := &http.Client{
		Timeout: barcodeHTTPTimeoutSec * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= barcodeImageMaxRedirects {
				return fmt.Errorf("stopped after %d redirects", barcodeImageMaxRedirects)
			}
			if req.URL.Scheme != schemeHTTPS {
				return fmt.Errorf("refusing non-HTTPS image redirect to %s", req.URL.Redacted())
			}
			return nil
		},
	}

	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		guarded := transport.Clone()
		guarded.Proxy = nil
		guarded.DialContext = validate.PolicyDialContext(barcodeImagePolicy)
		client.Transport = guarded
	}

	return client
}

// fetchImageBase64 fetches an image from the given HTTPS URL and returns it as a base64-encoded data URI.
func fetchImageBase64(ctx context.Context, imageURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return "", err
	}
	res, err := barcodeImageHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = res.Body.Close()
	}()

	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image fetch returned status %d", res.StatusCode)
	}

	contentType := res.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return "", fmt.Errorf("non-image content type: %s", contentType)
	}

	const maxImageBytes = 8 * 1024 * 1024
	limitedReader := io.LimitReader(res.Body, maxImageBytes+1)
	raw, err := io.ReadAll(limitedReader)
	if err != nil {
		return "", err
	}

	if len(raw) > maxImageBytes {
		return "", errors.New("product image exceeds the size limit")
	}

	mimeType := http.DetectContentType(raw)
	var prefix string
	switch mimeType {
	case "image/jpeg":
		prefix = "data:image/jpeg;base64,"
	case "image/png":
		prefix = "data:image/png;base64,"
	default:
		return "", fmt.Errorf("unsupported image type: %s", mimeType)
	}

	// Encode straight into a single buffer sized for prefix+payload so the data URI
	// is built without an intermediate base64 string and a second concat.
	out := make([]byte, len(prefix)+base64.StdEncoding.EncodedLen(len(raw)))
	copy(out, prefix)
	base64.StdEncoding.Encode(out[len(prefix):], raw)

	return string(out), nil
}

// enrichBarcodeImages uses one budget for all covers so slow image hosts do
// not delay the available product metadata by a separate timeout per image.
func enrichBarcodeImages(ctx context.Context, products []repo.BarcodeProduct) {
	ctx, cancel := context.WithTimeout(ctx, barcodeHTTPTimeoutSec*time.Second)
	defer cancel()

	for i := range products {
		if ctx.Err() != nil {
			return
		}

		p := &products[i]

		if len(p.ImageURL) == 0 {
			continue
		}

		// Validate URL is HTTPS
		u, err := url.Parse(p.ImageURL)
		if err != nil || u.Scheme != schemeHTTPS {
			log.Warn().Msg("Skipping non-HTTPS image URL: " + p.ImageURL)
			continue
		}

		base64Img, err := fetchImageBase64(ctx, p.ImageURL)
		if err != nil {
			log.Warn().Msg("Cannot fetch image for URL: " + p.ImageURL + ": " + err.Error())
			continue
		}
		p.ImageBase64 = base64Img
	}
}

// parseProviderList splits the providers parameter, dropping blanks and repeats.
func parseProviderList(raw string) []string {
	names := []string{}
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// selectLookups returns the lookups named in requested, in that order.
func selectLookups[T any](lookups []T, requested []string, name func(T) string) []T {
	selected := make([]T, 0, len(requested))
	for _, want := range requested {
		if i := slices.IndexFunc(lookups, func(l T) bool { return name(l) == want }); i >= 0 {
			selected = append(selected, lookups[i])
		}
	}
	return selected
}

// HandleProductSearchFromBarcode godoc
//
//	@Summary	Search EAN from Barcode
//	@Tags		Items
//	@Produce	json
//	@Param		productEAN		query		string	true	"barcode to be searched"
//	@Param		providers		query		string	false	"comma-separated ordered subset of providers to query; omit for all configured providers"
//	@Param		includeImages	query		string	false	"set to false to skip downloading product images"
//	@Success	200				{object}	[]repo.BarcodeProduct
//	@Router		/v1/products/search-from-barcode [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleProductSearchFromBarcode(conf config.BarcodeAPIConf) errchain.HandlerFunc {
	client := sources.NewPublicClient(barcodeHTTPTimeoutSec*time.Second, 4<<20, sources.Guard{}, ordinaryLookup{}, nil)
	return productSearch(conf, client)
}

// Ordinary inventory searches are outside enrichment runs. These adapters
// have zero default cost and no collection price override on this path.
type ordinaryLookup struct{}

func (ordinaryLookup) Reserve(_ context.Context, _ string, price int64) (func(context.Context, int64, bool), error) {
	if price != 0 {
		return nil, errors.New("paid source requires an enrichment run")
	}
	return func(context.Context, int64, bool) {}, nil
}

func productSearch(conf config.BarcodeAPIConf, client sources.Requester) errchain.HandlerFunc {
	type query struct {
		// 80 characters is the longest non-2D barcode length (GS1-128)
		EAN string `schema:"productEAN" validate:"required,max=80"`
		// Providers is a comma-separated, ordered subset of provider names. When
		// the parameter is absent every configured provider is queried.
		Providers string `schema:"providers" validate:"max=500"`
		// IncludeImages set to "false" skips downloading product images.
		IncludeImages string `schema:"includeImages"`
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		q, err := adapters.DecodeQuery[query](r)
		if err != nil {
			return err
		}

		log.Info().Msg("Processing barcode lookup request")
		// A provider timeout must not consume the server's write deadline and
		// prevent already available results from reaching the client.
		allowSlowResponse(w, r)

		spiderToken := strings.TrimSpace(conf.TokenBarcodespider)
		discogsToken := strings.TrimSpace(conf.TokenDiscogs)
		// www.ean-search.org/: not free

		// Example code: dewalt 5035048748428
		type lookup struct {
			name string
			run  func() ([]repo.BarcodeProduct, error)
		}
		lookups := []lookup{{
			name: "upcitemdb.com",
			run:  func() ([]repo.BarcodeProduct, error) { return productlookup.UPCItemDB(r.Context(), client, q.EAN) },
		}}

		if spiderToken != "" {
			lookups = append(lookups, lookup{
				name: "barcodespider.com",
				run: func() ([]repo.BarcodeProduct, error) {
					return productlookup.Barcodespider(r.Context(), client, spiderToken, q.EAN)
				},
			})
		}

		if discogsToken != "" {
			lookups = append(lookups, lookup{
				name: "discogs.com",
				run: func() ([]repo.BarcodeProduct, error) {
					return productlookup.Discogs(r.Context(), client, discogsToken, q.EAN)
				},
			})
		}

		for _, source := range productlookup.OpenFactsSources {
			lookups = append(lookups, lookup{
				name: source.Name,
				run: func() ([]repo.BarcodeProduct, error) {
					return productlookup.OpenFacts(r.Context(), client, conf.OpenFoodFactsContact, source, q.EAN)
				},
			})
		}

		failures := []string{}
		if r.URL.Query().Has("providers") {
			requested := parseProviderList(q.Providers)
			if slices.ContainsFunc(requested, func(name string) bool {
				return (name == "barcodespider.com" && spiderToken == "") ||
					(name == "discogs.com" && discogsToken == "")
			}) {
				failures = append(failures, lookupNotConfigured)
			}
			// Only ever narrow to what was asked for: an empty or unknown list
			// contacts nobody rather than falling back to every provider.
			lookups = selectLookups(lookups, requested, func(l lookup) string { return l.name })
		}

		results := make([][]repo.BarcodeProduct, len(lookups))
		errs := make([]error, len(lookups))
		var wg sync.WaitGroup
		for i, lookup := range lookups {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ps, err := lookup.run()
				if err != nil {
					log.Error().Str("provider", lookup.name).Msg("Could not retrieve product")
					errs[i] = err
				}
				results[i] = ps
			}()
		}
		wg.Wait()
		if err := r.Context().Err(); err != nil {
			return err
		}

		products := make([]repo.BarcodeProduct, 0, len(results))
		for _, result := range results {
			products = append(products, result...)
		}

		if q.IncludeImages != "false" {
			enrichBarcodeImages(r.Context(), products)
		}

		for _, err := range errs {
			if err != nil {
				if code := productlookup.ClassifyLookupError(err); code != "" {
					failures = append(failures, code)
				}
			}
		}
		if len(failures) != 0 {
			slices.Sort(failures)
			w.Header().Set(productLookupStatusHeader, strings.Join(slices.Compact(failures), ","))
		}

		if len(products) != 0 {
			return server.JSON(w, http.StatusOK, products)
		}

		return server.JSON(w, http.StatusNoContent, nil)
	}
}
