package textutils

import (
	"fmt"
	"strings"
)

// NaturalKey returns the text that puts names in natural order when compared as
// plain strings: "Box 2" before "Box 10", and capitals with small letters. Each
// number loses its leading zeros and gets its length in front, as three digits,
// so that a shorter number sorts first.
//
// "Box 2" and "Box 02" have the same key, so an order that must be stable needs
// something else to decide between equal keys.
//
// PostgreSQL has no function of its own for this. The repository layer writes the
// same key as an expression there, so both have to change together.
func NaturalKey(name string) string {
	name = strings.ToLower(name)
	start := strings.IndexFunc(name, isDigit)
	if start < 0 {
		return name
	}

	var b strings.Builder
	b.Grow(len(name) + 12)
	for start >= 0 {
		b.WriteString(name[:start])
		name = name[start:]
		end := strings.IndexFunc(name, func(r rune) bool { return !isDigit(r) })
		if end < 0 {
			end = len(name)
		}
		digits := strings.TrimLeft(name[:end], "0")
		_, _ = fmt.Fprintf(&b, "%03d%s", len(digits), digits)
		name = name[end:]
		start = strings.IndexFunc(name, isDigit)
	}
	b.WriteString(name)
	return b.String()
}

func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}
