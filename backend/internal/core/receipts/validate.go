// Package receipts validates structured receipt evidence.
package receipts

import (
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

// ParsedLine holds one cited line before currency normalization.
type ParsedLine struct {
	Description string   `json:"description"`
	SKU         string   `json:"sku"`
	Quantity    float64  `json:"quantity"`
	UnitPrice   *float64 `json:"unitPrice"`
	Discount    *float64 `json:"discount"`
	Total       *float64 `json:"total"`
	Page        int      `json:"page"`
}

// Parsed holds the document fields accepted from the extractor.
type Parsed struct {
	Kind        string       `json:"kind"`
	Merchant    string       `json:"merchant"`
	OrderNumber string       `json:"orderNumber"`
	Date        string       `json:"date"`
	Currency    string       `json:"currency"`
	Subtotal    *float64     `json:"subtotal"`
	Discount    *float64     `json:"discount"`
	Tax         *float64     `json:"tax"`
	Shipping    *float64     `json:"shipping"`
	Total       *float64     `json:"total"`
	Lines       []ParsedLine `json:"lines"`
}

var currencyCode = regexp.MustCompile("^[a-zA-Z]{3}$")

func validAmounts(values ...*float64) bool {
	for _, v := range values {
		if v != nil && !(*v >= 0 && *v <= 1e12) {
			return false
		}
	}
	return true
}

// Validate checks the decoded fields against the pages actually submitted.
func Validate(p Parsed, pages []docextract.Page) error {
	switch p.Kind {
	case "paid_receipt", "invoice", "order_confirmation", "delivery_notice", "quote", "return", "refund", "cancellation", "unknown":
	default:
		return docextract.ErrOutput
	}
	if _, err := time.Parse(time.DateOnly, p.Date); p.Date != "" && err != nil {
		return docextract.ErrOutput
	}
	if p.Currency != "" && !currencyCode.MatchString(p.Currency) || len(p.Merchant) > 255 || len(p.OrderNumber) > 128 || len(p.Lines) > 200 || !validAmounts(p.Subtotal, p.Discount, p.Tax, p.Shipping, p.Total) {
		return docextract.ErrOutput
	}
	seen := map[int]bool{}
	for _, page := range pages {
		seen[page.Number] = true
	}
	for _, l := range p.Lines {
		if !seen[l.Page] || strings.TrimSpace(l.Description) == "" || len(l.Description) > 4000 || len(l.SKU) > 128 || l.Quantity <= 0 || l.Quantity > 1e9 || math.IsNaN(l.Quantity) || !validAmounts(l.UnitPrice, l.Discount, l.Total) {
			return docextract.ErrOutput
		}
	}
	return nil
}
