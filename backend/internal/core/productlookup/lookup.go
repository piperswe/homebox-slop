package productlookup

import (
	"context"
	"errors"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// Config binds collection credentials and optional operator fallbacks to one run.
type Config struct {
	Client                                       sources.Requester
	Secrets                                      sources.Secrets
	Discogs, Barcodespider, OpenFoodFactsContact string
}

func (c Config) token(ctx context.Context, name, operator string) (string, error) {
	if c.Secrets != nil {
		v, err := c.Secrets.Secret(ctx, name)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(v) != "" {
			return v, nil
		}
	}
	return operator, nil
}

// Lookup returns available matches in the requested source order.
func Lookup(ctx context.Context, cfg Config, code string, enabled []string) []repo.BarcodeProduct {
	matches, _ := LookupChecked(ctx, cfg, code, enabled)
	return matches
}

// LookupChecked also reports refusal, rate limits and provider failures to the runner.
func LookupChecked(ctx context.Context, cfg Config, code string, enabled []string) ([]repo.BarcodeProduct, error) {
	canonical, ok := gtin.Parse(code)
	if !ok {
		return nil, errors.New("invalid product barcode")
	}
	var products []repo.BarcodeProduct
	var failures []error
	for _, name := range enabled {
		results, err := cfg.lookup(ctx, name, canonical)
		products = append(products, results...)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, sources.ErrReservation) || errors.Is(err, sources.ErrPrivateOutbound) {
				return products, err
			}
			failures = append(failures, err)
		}
	}
	return products, errors.Join(failures...)
}

func (c Config) lookup(ctx context.Context, name, code string) ([]repo.BarcodeProduct, error) {
	switch name {
	case "upcitemdb":
		return UPCItemDB(ctx, c.Client, code)
	case "discogs":
		key, err := c.token(ctx, name, c.Discogs)
		if err != nil {
			return nil, err
		}
		return Discogs(ctx, c.Client, key, code)
	case "barcodespider":
		key, err := c.token(ctx, name, c.Barcodespider)
		if err != nil {
			return nil, err
		}
		return Barcodespider(ctx, c.Client, key, code)
	case "openfacts":
		var all []repo.BarcodeProduct
		var failures []error
		for _, site := range OpenFactsSources {
			products, err := OpenFacts(ctx, c.Client, c.OpenFoodFactsContact, site, code)
			if err != nil {
				if errors.Is(err, sources.ErrReservation) || errors.Is(err, sources.ErrPrivateOutbound) {
					return all, err
				}
				failures = append(failures, err)
			}
			all = append(all, products...)
		}
		return all, errors.Join(failures...)
	}
	return nil, errors.New("unknown barcode source")
}
