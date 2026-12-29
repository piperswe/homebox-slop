package search

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// repoProductBarcodeLabel is the name the barcode had as a custom field. The
// managed projection keeps rendering it under that name.
const repoProductBarcodeLabel = "Product Barcode"

// privateQuery reports whether a free-text query names one of the collection's
// product barcodes. Both rankers call it before they contact any provider, so
// such a query is answered by exact and text search only.
//
// It reads the original query string, before tokenizing, deduplication or
// truncation, because a barcode is often typed in groups ("0360 0029 1452").
func privateQuery(ctx context.Context, db *ent.Client, gid uuid.UUID, query string) (bool, error) {
	candidates := barcodeCandidates(query)
	if len(candidates) == 0 {
		return false, nil
	}
	return db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), entity.ProductBarcodeIn(candidates...)).
		Exist(ctx)
}

// barcodeCandidates lists every spelling of every product code the query could
// contain: each whitespace token with its separators stripped, and every run
// of consecutive digit groups joined only by spaces or hyphens.
func barcodeCandidates(query string) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(digits string) {
		if len(digits) < 8 || len(digits) > 14 {
			return
		}
		code, ok := gtin.Parse(digits)
		if !ok {
			return
		}
		for _, v := range gtin.Variants(code) {
			if _, dup := seen[v]; !dup {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}

	for _, token := range strings.Fields(strings.ReplaceAll(query, `"`, " ")) {
		if digits, ok := gtin.Digits(token); ok {
			add(digits)
		}
	}

	// Maximal digit runs, each with whether only separators lie between it and
	// the run before it.
	type run struct {
		digits string
		joined bool
	}
	var (
		runs    []run
		current strings.Builder
		joined  = false
		between = false // any non-separator seen since the last run
		started = false
	)
	flush := func() {
		if current.Len() == 0 {
			return
		}
		runs = append(runs, run{digits: current.String(), joined: joined})
		current.Reset()
		started = true
		between = false
	}
	for _, r := range query {
		switch {
		case r >= '0' && r <= '9':
			if current.Len() == 0 {
				joined = started && !between
			}
			current.WriteRune(r)
		case gtin.IsSeparator(r):
			flush()
		default:
			flush()
			between = true
		}
	}
	flush()

	for start := range runs {
		var b strings.Builder
		for next := start; next < len(runs); next++ {
			if next > start && !runs[next].joined {
				break
			}
			b.WriteString(runs[next].digits)
			if b.Len() > 14 {
				break
			}
			add(b.String())
		}
	}
	return out
}
