// Package sources provides guarded research adapters.
package sources

import (
	"errors"
	"net/url"
	"strings"
	"sync"
)

// ErrPrivateOutbound deliberately omits the offending value.
var ErrPrivateOutbound = errors.New("outbound text contains a private identifier")

// Guard holds the private identifiers for one item.
type Guard struct {
	observed    *observations
	vin         string
	short, long []string
	invalid     bool
}

// NewGuard snapshots the identifiers before a run uses research tools.
func NewGuard(serial, assetID, vin, frame string, keys, observed []string) Guard {
	g := Guard{vin: vin, observed: &observations{}}
	for _, list := range [][]string{{serial, assetID, frame}, keys, observed} {
		for _, s := range list {
			parts, ok := tokens(s)
			if !ok {
				g.invalid = true
			}
			normalized := strings.Join(parts, "")
			if normalized == "" {
				continue
			}
			if len(normalized) < 5 {
				g.short = append(g.short, normalized)
			} else {
				g.long = append(g.long, normalized)
			}
		}
	}
	return g
}

func tokens(s string) ([]string, bool) {
	// Preserve literal percentages while decoding every well-formed escape.
	for i := 0; i <= 5; i++ {
		var b strings.Builder
		for pos := 0; pos < len(s); pos++ {
			if s[pos] == '%' && pos+2 < len(s) {
				if v, err := url.PathUnescape(s[pos : pos+3]); err == nil {
					b.WriteString(v)
					pos += 2
					continue
				}
			}
			b.WriteByte(s[pos])
		}
		if b.String() == s {
			return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }), true
		}
		s = b.String()
	}
	return nil, false
}

// Check refuses normalized identifiers and excessively nested URL escapes.
func (g Guard) Check(text string) error {
	if g.observed != nil {
		g.observed.RLock()
		defer g.observed.RUnlock()
		for _, extra := range g.observed.guards {
			if err := extra.Check(text); err != nil {
				return err
			}
		}
	}
	parts, ok := tokens(text)
	if !ok || g.invalid {
		return ErrPrivateOutbound
	}
	joined := strings.Join(parts, "")
	if g.vin != "" {
		vin, valid := tokens(g.vin)
		if !valid || strings.Contains(joined, strings.Join(vin, "")) {
			return ErrPrivateOutbound
		}
	}
	for _, secret := range g.long {
		if strings.Contains(joined, secret) {
			return ErrPrivateOutbound
		}
	}
	for _, secret := range g.short {
		for i := range parts {
			var word string
			for _, part := range parts[i:] {
				word += part
				if word == secret {
					return ErrPrivateOutbound
				}
				if len(word) >= len(secret) {
					break
				}
			}
		}
	}
	return nil
}

type observations struct {
	sync.RWMutex
	guards []Guard
}

// Observe protects newly discovered identifiers in every copy of this run's
// guard, including clients constructed before the photo conversation.
func (g *Guard) Observe(secrets []string) {
	if len(secrets) == 0 {
		return
	}
	if g.observed == nil {
		g.observed = &observations{}
	}
	extra := NewGuard("", "", "", "", nil, secrets)
	extra.observed = nil
	g.observed.Lock()
	defer g.observed.Unlock()
	g.observed.guards = append(g.observed.guards, extra)
}
