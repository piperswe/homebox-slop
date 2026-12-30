package sources

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"golang.org/x/time/rate"
)

// Reserver returns a settlement callback for each admitted source call.
type Reserver interface {
	Reserve(ctx context.Context, kind string, micros int64) (settle func(ctx context.Context, cost int64, known bool), err error)
}

// Secrets returns the collection value or an empty string when unset.
type Secrets interface {
	Secret(ctx context.Context, name string) (string, error)
}

// SourceInfo describes what an adapter sends and how it is billed.
type SourceInfo struct {
	Credentials []string `json:"credentials"`
	Name        string   `json:"name"`
	Receives    []string `json:"receives"`
	NeedsSecret bool     `json:"needsSecret"`
	Pricing     string   `json:"pricing"`
	PriceMicros int64    `json:"priceMicros"`
	PerSecond   float64  `json:"perSecond"`
}

// Free and PerCall are the supported source pricing models.
const (
	searchQueryData = "Search query"
	barcodeData     = "Product barcode"
	Free            = "free"
	PerCall         = "per_call"
)

func sourceInfo(name string, receives []string, pricing string, micros int64, perSecond float64) SourceInfo {
	keys := Credentials(name)
	return SourceInfo{Name: name, Receives: receives, Credentials: keys, NeedsSecret: len(keys) > 0, Pricing: pricing, PriceMicros: micros, PerSecond: perSecond}
}

// Catalog returns independently editable metadata without credential values.
func Catalog() []SourceInfo {
	catalog := []SourceInfo{
		sourceInfo("download", []string{"File URL"}, Free, 0, 1),
		sourceInfo("wayback", []string{"Page URL"}, Free, 0, 1),
		sourceInfo("icecat", []string{barcodeData}, Free, 0, 1),
		sourceInfo(fetchSource, []string{"Page URL"}, Free, 0, 1),
		sourceInfo("exa", []string{searchQueryData}, PerCall, 7000, 1),
		sourceInfo("kagi", []string{searchQueryData}, PerCall, 12000, 1),
		sourceInfo("browser_run", []string{"Page URL"}, PerCall, 0, 1),
		sourceInfo("musicbrainz", []string{barcodeData}, Free, 0, 1),
		sourceInfo("openlibrary", []string{barcodeData}, Unavailable, 0, 0),
		sourceInfo("rebrickable", []string{"Set number"}, Unavailable, 0, 0),
		sourceInfo("igdb", []string{"Game title"}, Unavailable, 0, 0),
		sourceInfo("ifixit", []string{searchQueryData}, Unavailable, 0, 0),
		sourceInfo("fcc", []string{"FCC ID"}, Unavailable, 0, 0),
		sourceInfo("lvfs", []string{searchQueryData}, Unavailable, 0, 0),
		sourceInfo("nhtsa_recalls", []string{"Make, model and model year"}, Free, 0, 1),
		sourceInfo("nhtsa", []string{"Vehicle identification number"}, Free, 0, 1),
		sourceInfo("upcitemdb", []string{barcodeData}, Free, 0, 1),
		sourceInfo("openfacts", []string{barcodeData}, Free, 0, 1),
		sourceInfo("barcodespider", []string{barcodeData}, PerCall, 0, 1),
		sourceInfo("discogs", []string{barcodeData, "Release ID"}, PerCall, 0, 1),
		// No live listing adapter is licensed for retained, model-visible evidence.
		sourceInfo("ebay", []string{searchQueryData}, Unavailable, 0, 0),
		sourceInfo("pricecharting", []string{searchQueryData}, Unavailable, 0, 0),
		sourceInfo("discogs_market", []string{searchQueryData}, Unavailable, 0, 0),
	}
	return append(catalog, fixtureCatalog()...)
}

// Unavailable identifies a source with no permitted live adapter.
const Unavailable = "unavailable"

// Credentials returns storage names, never secret values.
func Credentials(name string) []string {
	switch name {
	case "ebay":
		return []string{"ebay_client_id", "ebay_client_secret"}
	case "discogs_market":
		return []string{"discogs"}
	case "icecat", "exa", "kagi", "browser_run", "barcodespider", "discogs", "pricecharting":
		return []string{name}
	}
	return []string{}
}

// Price validates an optional collection override in micro-USD.
func (s SourceInfo) Price(options map[string]string) (int64, error) {
	v, set := options["price_micros"]
	if !set {
		return s.PriceMicros, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 || n > 100000000 {
		return 0, errors.New("price_micros must be an integer from 0 to 100000000")
	}
	return n, nil
}

type limits map[string]*rate.Limiter

func newLimits(catalog []SourceInfo) limits {
	l := limits{}
	for _, s := range catalog {
		if s.Pricing == Unavailable {
			continue
		}
		l[s.Name] = rate.NewLimiter(rate.Limit(s.PerSecond), 1)
	}
	return l
}

func (l limits) wait(ctx context.Context, name string) error {
	if l[name] == nil {
		return errors.New("unknown research source")
	}
	return l[name].Wait(ctx)
}

var sharedLimits = newLimits(Catalog())

// Wait shares each source's request allowance across all runs.
func Wait(ctx context.Context, name string) error { return sharedLimits.wait(ctx, name) }

// AllowedStage is the server-side source consent matrix.
func AllowedStage(name, stage string) bool {
	if fixture := FixtureSearch(); fixture != nil && name == fixture.Name() {
		name = "exa"
	}
	switch name {
	case fetchSource, "browser_run":
		if stage == "cable" {
			return true
		}
		fallthrough
	case "exa", "kagi":
		return slices.Contains([]string{"identify", "record", "documents", "drivers", "warranty", "value", "garage"}, stage)
	case "download":
		return slices.Contains([]string{"documents", "drivers", "warranty", "garage"}, stage)
	case "wayback":
		return stage == "documents" || stage == "drivers"
	case "ifixit":
		return stage == "documents"
	case "lvfs":
		return stage == "drivers"
	case "nhtsa_recalls":
		return stage == "garage"
	case "ebay", "pricecharting", "discogs_market":
		return stage == "value"
	default:
		return stage == "identify"
	}
}

const fetchSource = "fetch"
