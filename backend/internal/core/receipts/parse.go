package receipts

import (
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts/admit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// TruncatedNote identifies documents for which order discounts require review.
const TruncatedNote = "Only the first 6 pages were read."

const unallocatedNote = "Order discount could not be allocated."

// Normalize converts validated extraction data to the collection registry's minor units.
func Normalize(p Parsed, reg *currencies.CurrencyRegistry, truncated bool) (repo.ReceiptParsedFields, []repo.ReceiptLineCreate, error) {
	clean := func(s string) string { return admit.Scrub(strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))) }
	h := repo.ReceiptParsedFields{Kind: p.Kind, Merchant: clean(p.Merchant), OrderDate: p.Date, OrderNumber: clean(p.OrderNumber), Currency: strings.ToUpper(p.Currency)}
	exp, known := reg.Decimals(h.Currency)
	h.CurrencyExponent = exp
	var notes []string
	if truncated {
		notes = append(notes, TruncatedNote)
	}
	if !known {
		notes = append(notes, "Unknown currency")
	}
	var err error
	amount := func(v *float64) *int64 {
		if v == nil || !known || err != nil {
			return nil
		}
		var n int64
		n, err = minor(*v, 1, exp)
		return &n
	}
	h.Subtotal, h.Total, h.Discount, h.Tax, h.Shipping = amount(p.Subtotal), amount(p.Total), amount(p.Discount), amount(p.Tax), amount(p.Shipping)
	lines := make([]repo.ReceiptLineCreate, len(p.Lines))
	totals := make([]int64, len(lines))
	eligible := h.Discount != nil && *h.Discount > 0
	for i, v := range p.Lines {
		l := repo.ReceiptLineCreate{Position: i + 1, Description: clean(v.Description), SKU: clean(v.SKU), Quantity: v.Quantity, Page: v.Page, UnitPrice: amount(v.UnitPrice), LineTotal: amount(v.Total), Discount: amount(v.Discount)}
		if err != nil || l.Description == "" {
			return h, nil, docextract.ErrOutput
		}
		if l.LineTotal == nil && l.UnitPrice != nil {
			n, e := minor(*v.UnitPrice, v.Quantity, exp)
			if e != nil || l.Discount != nil && *l.Discount > n {
				return h, nil, docextract.ErrOutput
			}
			if l.Discount != nil {
				n -= *l.Discount
			}
			l.LineTotal = &n
		}
		if l.Discount != nil && *l.Discount > 0 || l.LineTotal == nil {
			eligible = false
		} else {
			totals[i] = *l.LineTotal
		}
		lines[i] = l
	}
	if eligible {
		allocated := AllocateDiscount(totals, *h.Discount)
		var sum int64
		for i, n := range allocated {
			lines[i].AllocatedDiscount = n
			sum += n
		}
		if sum == 0 {
			notes = append(notes, unallocatedNote)
		} else {
			notes = append(notes, "Order discount allocated in proportion to line totals.")
		}
	} else if h.Discount != nil && *h.Discount > 0 {
		// A line with its own discount or no total leaves the order discount
		// unshared, so no line's price reflects it.
		notes = append(notes, unallocatedNote)
	}
	h.Notes = strings.Join(notes, " ")
	return h, lines, err
}
