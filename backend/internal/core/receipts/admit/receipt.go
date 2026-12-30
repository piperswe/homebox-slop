// Package admit validates original receipts before upload or archive restore.
package admit

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

// MaxBytes limits each original independently of multipart or archive overhead.
const MaxBytes = 25 << 20

// ErrInvalid reports an inadmissible original without revealing its contents.
var ErrInvalid = errors.New("invalid receipt file or filename")

// Receipt verifies the original and returns only safe display metadata.
func Receipt(ctx context.Context, data []byte, filename string) (kind, mime, name string, err error) {
	name = strings.TrimSpace(filename)
	if len(data) == 0 || len(data) > MaxBytes || !utf8.ValidString(name) || len(name) > 255 || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || strings.IndexFunc(filename, unicode.IsControl) >= 0 {
		return "", "", "", ErrInvalid
	}
	name = Scrub(name)
	if len(name) > 255 {
		return "", "", "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	kind, _, err = docextract.Describe(ctx, data, docextract.ReceiptLimits)
	if err != nil {
		return "", "", "", ErrInvalid
	}
	switch kind {
	case "pdf":
		mime = "application/pdf"
	case "image":
		mime = http.DetectContentType(data)
	case "eml":
		mime = "message/rfc822"
	default:
		return "", "", "", ErrInvalid
	}
	return kind, mime, name, nil
}

var (
	card    = regexp.MustCompile(`[0-9](?:[ -]*[0-9]){11,18}`)
	payment = regexp.MustCompile(`(?i)(?:ending in|\*{4}|x{4})[ -]*[0-9]{4}|\b[A-Z]{2}[0-9]{2}(?:[ ]?[A-Z0-9]){11,30}\b`)
)

// Scrub redacts payment identifiers from derived text without altering the original.
func Scrub(s string) string {
	s = payment.ReplaceAllString(s, "[removed]")
	return card.ReplaceAllStringFunc(s, func(v string) string {
		sum := 0
		double := false
		for i := len(v) - 1; i >= 0; i-- {
			if v[i] == ' ' || v[i] == '-' {
				continue
			}
			n := int(v[i] - '0')
			if double {
				n *= 2
				if n > 9 {
					n -= 9
				}
			}
			sum += n
			double = !double
		}
		if sum%10 == 0 {
			return "[removed]"
		}
		return v
	})
}
