package garage

import (
	"fmt"
	"math"
	"slices"
	"time"
)

type ServiceCost struct {
	Payer            string      `json:"payer"`
	CostKind         string      `json:"costKind"`
	Currency         string      `json:"currency,omitempty"         extensions:"x-nullable,x-omitempty"`
	TotalMinor       *int64      `json:"totalMinor,omitempty"       extensions:"x-nullable,x-omitempty"`
	Converted        *CostAmount `json:"converted,omitempty"        extensions:"x-nullable,x-omitempty"`
	ConversionSource string      `json:"conversionSource,omitempty" extensions:"x-nullable,x-omitempty"`
}

func (c ServiceCost) Validate(currency string) error {
	if c.Converted != nil || c.ConversionSource != "" || (c.Currency != "" && c.Currency != currency) {
		return fmt.Errorf("%w: provide a valid amount in the collection currency", ErrServiceInput)
	}
	return c.ValidateTransaction(currency)
}

func (c ServiceCost) ValidateTransaction(collectionCurrency string) error {
	if !slices.Contains([]string{"current_owner", "previous_owner", "unknown"}, c.Payer) {
		return fmt.Errorf("%w: choose who paid for the work", ErrServiceInput)
	}
	if err := c.validateConversion(collectionCurrency); err != nil {
		return err
	}
	if c.CostKind == "unknown" && c.TotalMinor == nil && c.Currency == "" {
		return nil
	}
	if !ServiceText(c.Currency, 10, true) || c.TotalMinor == nil || *c.TotalMinor < 0 || *c.TotalMinor > MaxMinorUnits {
		return fmt.Errorf("%w: provide a valid amount in the transaction currency", ErrServiceInput)
	}
	switch c.CostKind {
	case "actual", "estimate":
		return nil
	case "no_charge":
		if *c.TotalMinor == 0 {
			return nil
		}
	}
	return fmt.Errorf("%w: invalid cost kind or amount", ErrServiceInput)
}

func (c ServiceCost) validateConversion(collectionCurrency string) error {
	if c.Converted == nil && c.ConversionSource == "" {
		return nil
	}
	if c.Converted == nil || c.TotalMinor == nil || c.Currency == collectionCurrency || c.Converted.Currency != collectionCurrency ||
		(*c.TotalMinor == 0) != (c.Converted.Minor == 0) || !ServiceText(c.ConversionSource, 255, true) {
		return fmt.Errorf("%w: enter the confirmed collection-currency amount and conversion source", ErrServiceInput)
	}
	if err := c.Converted.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrServiceInput, err)
	}
	return nil
}

func (c ServiceCost) CountsAsSpend() bool {
	return c.Payer == "current_owner" && c.TotalMinor != nil && (c.CostKind == "actual" || c.CostKind == "no_charge")
}

func (c ServiceCost) LegacySpend(collectionCurrency string) bool {
	return c.CountsAsSpend() && (c.Currency == collectionCurrency || c.Converted != nil)
}

func (c ServiceCost) LegacyCostIn(collectionCurrency string, exponent int) float64 {
	if !c.LegacySpend(collectionCurrency) {
		return 0
	}
	if c.Converted != nil {
		return float64(c.Converted.Minor) / math.Pow10(c.Converted.Exponent)
	}
	return c.LegacyCost(exponent)
}

func (c ServiceCost) LegacyCost(exponent int) float64 {
	if c.CountsAsSpend() {
		return float64(*c.TotalMinor) / math.Pow10(exponent)
	}
	return 0
}

type ServiceBreakdown struct {
	PartsMinor    *int64 `json:"partsMinor,omitempty"    extensions:"x-nullable,x-omitempty"`
	LaborMinor    *int64 `json:"laborMinor,omitempty"    extensions:"x-nullable,x-omitempty"`
	DiscountMinor *int64 `json:"discountMinor,omitempty" extensions:"x-nullable,x-omitempty"`
	AmountMinor   *int64 `json:"amountMinor,omitempty"   extensions:"x-nullable,x-omitempty"`
}

func (b ServiceBreakdown) Total() (*int64, error) {
	anyDetail := b.PartsMinor != nil || b.LaborMinor != nil || b.DiscountMinor != nil
	sum := int64(0)
	for i, amount := range []*int64{b.PartsMinor, b.LaborMinor, b.DiscountMinor, b.AmountMinor} {
		if amount == nil {
			continue
		}
		if *amount < -MaxMinorUnits || *amount > MaxMinorUnits || (i < 2 && *amount < 0) || (i == 2 && *amount > 0) {
			return nil, fmt.Errorf("%w: invalid cost breakdown", ErrServiceInput)
		}
		if i < 3 {
			sum += *amount
		}
	}
	if anyDetail {
		if b.AmountMinor != nil && *b.AmountMinor != sum {
			return nil, fmt.Errorf("%w: breakdown must match its line amount", ErrServiceInput)
		}
		return &sum, nil
	}
	return b.AmountMinor, nil
}

type HistoricalDate struct {
	Precision string `json:"precision"`
	DateFrom  string `json:"dateFrom,omitempty" extensions:"x-nullable,x-omitempty"`
	DateTo    string `json:"dateTo,omitempty"   extensions:"x-nullable,x-omitempty"`
}

// Bounds are optional only when the calendar date was never known.
func (d HistoricalDate) Validate(today string) error {
	if d.Precision == "unknown" && d.DateFrom == "" && d.DateTo == "" {
		return nil
	}
	if !ValidServiceDay(d.DateFrom) || !ValidServiceDay(d.DateTo) || d.DateFrom > d.DateTo || d.DateFrom > today {
		return fmt.Errorf("%w: provide valid historical date bounds", ErrServiceInput)
	}
	from, _ := time.Parse(time.DateOnly, d.DateFrom)
	to, _ := time.Parse(time.DateOnly, d.DateTo)
	switch d.Precision {
	case "day":
		if from.Equal(to) {
			return nil
		}
	case "month":
		if from.Day() == 1 && from.AddDate(0, 1, -1).Equal(to) {
			return nil
		}
	case "year":
		if from.YearDay() == 1 && from.AddDate(1, 0, -1).Equal(to) {
			return nil
		}
	case "range":
		if from.Before(to) {
			return nil
		}
	}
	return fmt.Errorf("%w: date bounds must match the reported precision", ErrServiceInput)
}
