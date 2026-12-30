// Package gtin validates product barcodes (UPC-A, EAN-13 and EAN-8) and gives
// each one canonical spelling. It accepts exactly what parseProductBarcode in
// frontend/lib/product-barcode.ts accepts when no scanner symbology is given;
// both read testdata/vectors.json.
package gtin

import "strings"

// isSpace reports whether r is whitespace as ECMAScript's \s defines it, so a
// code pasted with tabs or non-breaking spaces parses the same on both sides.
func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// IsSeparator reports whether r may sit between the digit groups of a code.
func IsSeparator(r rune) bool {
	return r == '-' || isSpace(r)
}

// Digits removes the separators Parse ignores. ok is false when anything other
// than ASCII digits remains or nothing remains.
func Digits(s string) (digits string, ok bool) {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case IsSeparator(r):
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			return "", false
		}
	}
	return b.String(), b.Len() > 0
}

func validCheckDigit(digits string) bool {
	sum := 0
	weight := 3
	for i := len(digits) - 2; i >= 0; i-- {
		sum += int(digits[i]-'0') * weight
		weight = 4 - weight
	}
	return (10-sum%10)%10 == int(digits[len(digits)-1]-'0')
}

// Parse returns the canonical digits of a UPC-A, EAN-13 or EAN-8 code. A
// UPC-A and its leading-zero EAN-13 share the 12-digit form.
func Parse(s string) (code string, ok bool) {
	digits, ok := Digits(s)
	if !ok {
		return "", false
	}
	switch len(digits) {
	case 8, 12, 13:
	default:
		return "", false
	}
	if !validCheckDigit(digits) {
		return "", false
	}
	if len(digits) == 13 && digits[0] == '0' {
		return digits[1:], true
	}
	return digits, true
}

// Valid reports whether s parses as a product barcode.
func Valid(s string) bool {
	_, ok := Parse(s)
	return ok
}

// Variants lists every exact spelling a canonical code may be written as.
func Variants(code string) []string {
	if len(code) == 12 {
		return []string{code, "0" + code}
	}
	return []string{code}
}

// ValidLabel accepts only unformatted GTINs, including 14-digit carton labels.
// Item entry continues to accept only the retail formats supported by Parse.
func ValidLabel(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
		digits, ok := Digits(s)
		return ok && digits == s && validCheckDigit(s)
	default:
		return false
	}
}
