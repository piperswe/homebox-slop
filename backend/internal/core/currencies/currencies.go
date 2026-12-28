// Package currencies provides a shared definition of currencies. This uses a global
// variable to hold the currencies.
package currencies

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/samber/lo"
)

//go:embed currencies.json
var defaults []byte

const (
	MinDecimals = 0
	MaxDecimals = 18
)

// clampDecimals ensures the decimals value is within a safe range [0, 18]
func clampDecimals(decimals int, code string) int {
	original := decimals
	if decimals < MinDecimals {
		decimals = MinDecimals
		log.Printf("WARNING: Currency %s had negative decimals (%d), normalized to %d", code, original, decimals)
	} else if decimals > MaxDecimals {
		decimals = MaxDecimals
		log.Printf("WARNING: Currency %s had excessive decimals (%d), normalized to %d", code, original, decimals)
	}
	return decimals
}

type CollectorFunc func() ([]Currency, error)

func CollectJSON(reader io.Reader) CollectorFunc {
	return func() ([]Currency, error) {
		var entries []struct {
			Currency
			Precision *int `json:"decimals"`
		}
		decoder := json.NewDecoder(reader)
		if err := decoder.Decode(&entries); err != nil {
			return nil, err
		}
		// A configuration file must contain one complete JSON document.
		// Decoding once alone would silently accept trailing data.
		var trailing json.RawMessage
		if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
			if err == nil {
				return nil, errors.New("currency configuration contains multiple JSON values")
			}
			return nil, err
		}

		if entries == nil {
			return nil, nil
		}
		currencies := make([]Currency, len(entries))
		for i, entry := range entries {
			currencies[i] = entry.Currency
			decimals := 2
			if entry.Precision != nil {
				decimals = *entry.Precision
			}
			currencies[i].Decimals = clampDecimals(decimals, entry.Code)
		}

		return currencies, nil
	}
}

func CollectDefaults() CollectorFunc {
	return CollectJSON(bytes.NewReader(defaults))
}

func CollectionCurrencies(collectors ...CollectorFunc) ([]Currency, error) {
	out := make([]Currency, 0, len(collectors))
	for i := range collectors {
		c, err := collectors[i]()
		if err != nil {
			return nil, err
		}

		out = append(out, c...)
	}

	return out, nil
}

type Currency struct {
	Name     string `json:"name"`
	Code     string `json:"code"`
	Local    string `json:"local"`
	Symbol   string `json:"symbol"`
	Decimals int    `json:"decimals"`
}

type CurrencyRegistry struct {
	mu       sync.RWMutex
	registry map[string]Currency
}

func NewCurrencyService(currencies []Currency) *CurrencyRegistry {
	registry := lo.SliceToMap(currencies, func(c Currency) (string, Currency) {
		// Normalize the stored currency and map key together, so later
		// configurations override the same currency regardless of casing.
		c.Code = strings.ToUpper(c.Code)
		c.Decimals = clampDecimals(c.Decimals, c.Code)
		return c.Code, c
	})

	return &CurrencyRegistry{
		registry: registry,
	}
}

func (cs *CurrencyRegistry) Slice() []Currency {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	out := lo.Values(cs.registry)

	slices.SortFunc(out, func(a, b Currency) int {
		if a.Name < b.Name {
			return -1
		}

		if a.Name > b.Name {
			return 1
		}

		return 0
	})

	return out
}

func (cs *CurrencyRegistry) IsSupported(code string) bool {
	upper := strings.ToUpper(code)

	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return lo.HasKey(cs.registry, upper)
}

// Decimals returns the number of minor-unit digits for a configured currency.
func (cs *CurrencyRegistry) Decimals(code string) (int, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	currency, found := cs.registry[strings.ToUpper(code)]
	return currency.Decimals, found
}
