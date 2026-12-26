package garage

import (
	"math/big"
	"time"
)

const (
	forecastWindow  = 365
	forecastMinSpan = 30
	usageStaleAfter = 90
)

type UsageForecast struct {
	Basis          string `json:"basis"`
	AnnualUse      string `json:"annualUse"`
	EstimatedKnown string `json:"estimatedKnown"`
	Unit           string `json:"unit"`
	BaselineDate   string `json:"baselineDate"`
	AsOf           string `json:"asOf"`
}

func calendarDays(start, end string) int64 {
	a, _ := time.Parse(time.DateOnly, start)
	b, _ := time.Parse(time.DateOnly, end)
	return (b.Unix() - a.Unix()) / 86400
}

func (h UsageHistory) Stale(today string) bool {
	return len(h.Samples) != 0 && calendarDays(h.Samples[len(h.Samples)-1].Date, today) >= usageStaleAfter
}

// Forecast uses recent observed usage over calendar days, or the annual rate
// supplied by the user. It always projects from the latest confirmed sample.
func (h UsageHistory) Forecast(today, unit string, dimension Dimension, annualOverride string) (*UsageForecast, error) {
	annual, basis, baseline, err := h.annualRate(annualOverride)
	if err != nil || annual == nil {
		return nil, err
	}
	latest := h.Samples[len(h.Samples)-1]
	known, _ := new(big.Rat).SetString(latest.Known)
	estimated := new(big.Rat).Mul(annual, big.NewRat(max(0, calendarDays(latest.Date, today)), forecastWindow))
	estimated.Add(estimated, known)
	rate, err := DisplayQuantity(annual.RatString(), unit, dimension)
	if err != nil {
		return nil, err
	}
	total, err := DisplayQuantity(estimated.RatString(), unit, dimension)
	if err != nil {
		return nil, err
	}
	return &UsageForecast{Basis: basis, AnnualUse: rate, EstimatedKnown: total, Unit: unit, BaselineDate: baseline, AsOf: today}, nil
}

// ExactAnnualRate uses the same observations as Forecast and retains the exact
// normalized fraction for downstream projections.
func (h UsageHistory) ExactAnnualRate(annualOverride string) (string, error) {
	annual, _, _, err := h.annualRate(annualOverride)
	if err != nil || annual == nil {
		return "", err
	}
	return annual.RatString(), nil
}

func (h UsageHistory) annualRate(annualOverride string) (*big.Rat, string, string, error) {
	if len(h.Samples) == 0 {
		return nil, "", "", nil
	}
	latest := h.Samples[len(h.Samples)-1]
	known, _ := new(big.Rat).SetString(latest.Known)
	annual := new(big.Rat)
	basis, baseline := "annual_override", latest.Date
	if annualOverride != "" {
		if _, ok := annual.SetString(annualOverride); !ok {
			return nil, "", "", ErrUsageInput
		}
	} else {
		basis = "confirmed_history"
		found := false
		for _, first := range h.Samples {
			span := calendarDays(first.Date, latest.Date)
			// The window ends at the latest observation. Stale data is flagged
			// separately so the projection's evidentiary basis remains visible.
			if first.Continuity != latest.Continuity || span > forecastWindow || span < forecastMinSpan {
				continue
			}
			old, _ := new(big.Rat).SetString(first.Known)
			annual.Sub(known, old).Mul(annual, big.NewRat(forecastWindow, span))
			baseline, found = first.Date, true
			break
		}
		if !found {
			return nil, "", "", nil
		}
	}
	return annual, basis, baseline, nil
}
