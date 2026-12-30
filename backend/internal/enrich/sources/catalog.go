package sources

import (
	"context"
	"errors"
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
	Name        string   `json:"name"`
	Receives    []string `json:"receives"`
	NeedsSecret bool     `json:"needsSecret"`
	Pricing     string   `json:"pricing"`
	PriceMicros int64    `json:"priceMicros"`
	PerSecond   float64  `json:"perSecond"`
}

// Free and PerCall are the supported source pricing models.
const (
	barcodeData = "Product barcode"
	Free        = "free"
	PerCall     = "per_call"
)

// Catalog returns independently editable metadata without credentials.
func Catalog() []SourceInfo {
	return []SourceInfo{
		{"download", []string{"File URL"}, false, Free, 0, 1},
		{"wayback", []string{"Page URL"}, false, Free, 0, 1},
		{"icecat", []string{barcodeData}, true, Free, 0, 1},
		{"fetch", []string{"Page URL"}, false, Free, 0, 1},
		{"exa", []string{"Search query"}, true, PerCall, 7000, 1},
		{"kagi", []string{"Search query"}, true, PerCall, 12000, 1},
		{"browser_run", []string{"Page URL"}, true, PerCall, 0, 1},
		{"nhtsa", []string{"Vehicle identification number"}, false, Free, 0, 1},
		{"upcitemdb", []string{barcodeData}, false, Free, 0, 1},
		{"openfacts", []string{barcodeData}, false, Free, 0, 1},
		{"barcodespider", []string{barcodeData}, true, PerCall, 0, 1},
		{"discogs", []string{barcodeData, "Release ID"}, true, PerCall, 0, 1},
	}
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
