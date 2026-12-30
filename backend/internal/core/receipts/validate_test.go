package receipts

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

func TestValidate(t *testing.T) {
	pages := []docextract.Page{{Number: 1}}
	p := Parsed{Kind: "invoice", Currency: "USD", Date: "2024-02-29", Lines: []ParsedLine{{Description: "part", Page: 1, Quantity: 1}}}
	require.NoError(t, Validate(p, pages))
	for _, mutate := range []func(*Parsed){func(p *Parsed) { p.Kind = "bad" }, func(p *Parsed) { p.Currency = "a42" }, func(p *Parsed) { p.Date = "2023-02-29" }, func(p *Parsed) { n := -1.; p.Total = &n }, func(p *Parsed) { p.Lines = make([]ParsedLine, 201) }, func(p *Parsed) { p.Lines[0].Page = 2 }} {
		bad := p
		mutate(&bad)
		require.Error(t, Validate(bad, pages))
	}
}
