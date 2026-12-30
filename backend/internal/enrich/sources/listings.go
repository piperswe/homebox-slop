package sources

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Listing preserves the observed price without rounding or currency conversion.
type Listing struct {
	Source, Title, URL, Condition, Currency, Kind string
	AmountMinor                                   int64
	Exponent                                      int
	AsOf                                          time.Time
}

// ListingSource returns offers or guide records in provider order.
type ListingSource interface {
	Name() string
	Kind() string
	Search(context.Context, string, int) ([]Listing, error)
}

var (
	ebayItem     = regexp.MustCompile(`^/itm/(?:[a-zA-Z0-9_-]+/)?[0-9]{9,15}/?$`)
	discogsItem  = regexp.MustCompile(`^/sell/item/[0-9]+/?$`)
	guidePage    = regexp.MustCompile(`^/game/[0-9]+/?$`)
	currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
)

// IsItemPage excludes search, statistics and guide URLs. Only canonical links
// without tracking parameters or fragments may enter retained evidence.
func (l Listing) IsItemPage() bool {
	u, ok := l.publicURL()
	if !ok || l.Kind != "asking" {
		return false
	}
	switch l.Source {
	case "ebay":
		switch u.Host {
		case "www.ebay.com", "www.ebay.co.uk", "www.ebay.ca", "www.ebay.com.au", "www.ebay.de", "www.ebay.fr", "www.ebay.it", "www.ebay.es":
			return ebayItem.MatchString(u.EscapedPath())
		}
	case "discogs_market":
		return u.Host == "www.discogs.com" && discogsItem.MatchString(u.EscapedPath())
	}
	return false
}

func (l Listing) publicURL() (*url.URL, bool) {
	u, err := url.Parse(l.URL)
	return u, err == nil && u.Scheme == "https" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.String() == l.URL
}

// SafeForModel checks all provider strings before evidence registration.
func (l Listing) SafeForModel(g Guard) bool {
	if !currencyCode.MatchString(l.Currency) || l.Amount() == "" {
		return false
	}
	for _, s := range []string{l.Source, l.Kind, l.Currency, l.Title, l.Condition, l.URL, l.Amount()} {
		if g.Check(s) != nil {
			return false
		}
	}
	if l.IsItemPage() {
		return true
	}
	u, ok := l.publicURL()
	return ok && l.Kind == "guide" && l.Source == "pricecharting" && u.Host == "www.pricecharting.com" && guidePage.MatchString(u.EscapedPath())
}

// Amount formats nonnegative minor units exactly, even beyond float precision.
func (l Listing) Amount() string {
	if l.AmountMinor < 0 || l.Exponent < 0 || l.Exponent > 9 {
		return ""
	}
	digits := strconv.FormatInt(l.AmountMinor, 10)
	if l.Exponent == 0 {
		return digits
	}
	digits = strings.Repeat("0", max(0, l.Exponent+1-len(digits))) + digits
	split := len(digits) - l.Exponent
	return digits[:split] + "." + digits[split:]
}
