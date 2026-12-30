package enrich

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

func TestValueMoney(t *testing.T) {
	for _, c := range []struct {
		raw  string
		exp  int
		want int64
	}{{"0.29", 2, 29}, {"1.001", 3, 1001}, {"1", 0, 1}, {"0", 2, 0}, {"", 2, -1}, {"1.00", 0, -1}, {"-1", 2, -1}, {"1e2", 2, -1}, {"9007199254740993", 0, -1}, {"999999999999999999999", 2, -1}} {
		n, ok := valueMinor(c.raw, c.exp)
		require.Equal(t, c.want >= 0, ok, c.raw)
		if ok {
			require.Equal(t, c.want, n)
		}
	}
}
func TestValueResearch(t *testing.T) {
	rc := &RunContext{Retrieved: &Retrieved{}}
	s := ValueSnapshot{Currency: "USD", Exponent: 2}
	p := ValueProposal{Currency: "USD", Amount: "0.29", Basis: "limited", Scope: "standalone", Ownership: "personal", Limitation: "Few offers"}
	rc.Retrieved.RecordSearch("web_search", true)
	_, err := CheckValue(p, s, rc)
	require.Error(t, err)
	rc.Retrieved.NextTurn()
	_, err = CheckValue(p, s, rc)
	require.NoError(t, err)
	for _, bad := range []string{"", "Sold last week", "USD 50", "$9", "https://example.com"} {
		p.Limitation = bad
		_, err = CheckValue(p, s, rc)
		require.Error(t, err, bad)
	}
	p.Limitation = ""
	p.Basis = "guide"
	p.Listings = []string{rc.Retrieved.AddListing(sources.Listing{Source: "pricecharting", Kind: "guide", Currency: "JPY", AmountMinor: 123, URL: "https://www.pricecharting.com/game/123"})}
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
	rc.Retrieved.NextTurn()
	v, err := CheckValue(p, s, rc)
	require.NoError(t, err)
	require.NotEmpty(t, v.Limitation)
	p.Basis = "asking"
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
	v.Adjustments = strings.Repeat("猫", 500)
	day := types.DateFromString("2026-12-30")
	text, err := ComposeJustification(v, day, "Reviewed")
	require.NoError(t, err)
	require.True(t, utf8.ValidString(text))
	require.LessOrEqual(t, len(text), 1000)
	for _, part := range []string{"123 JPY", "2026-12-30", v.Limitation, "https://www.pricecharting.com/game/123", "Reviewed"} {
		require.Contains(t, text, part)
	}
	_, err = ComposeJustification(v, day, strings.Repeat("猫", 500))
	require.Error(t, err)
}

func TestValueEvidenceGuard(t *testing.T) {
	guard := NewGuard("CANARY111", "", "", "", nil, nil)
	got := scrubValue(guard, map[string]any{"CANARY111": "bad", "records": []any{"safe", "CANARY111"}})
	require.NotContains(t, string(writerJSON(got)), "CANARY111")
	require.Contains(t, string(writerJSON(got)), "safe")
}

func TestValueWarnings(t *testing.T) {
	v := Valuation{ValueProposal: ValueProposal{Limitation: "Few offers", Scope: includesChildren}}
	s := ValueSnapshot{Quantity: 2, Known: true, Children: []repo.ValueRelative{{Worth: new(12.5)}}, Exponent: 2, Currency: "USD"}
	key, reasons := valueReasons(v, s, false)
	require.Equal(t, "limitation", key)
	require.Len(t, reasons, 4)
	require.Contains(t, reasons[2], "12.50 USD")
	s.Known = false
	v.Limitation = ""
	key, _ = valueReasons(v, s, true)
	require.Equal(t, "children", key)
	s.Children[0].Worth = new(1.123)
	key, _ = valueReasons(v, s, true)
	require.Equal(t, "children_unknown", key)
}
func TestSkipByMemory_ValueReopensByAge(t *testing.T) {
	day := types.DateFromString("2026-01-01")
	rc := &RunContext{Settings: repo.DefaultEnrichSettings(), value: ValueSnapshot{Amount: new(0.0), Day: day}}
	m := repo.EnrichMemory{Fingerprint: "same", State: "verified"}
	now := day.Time().AddDate(0, 0, 365)
	require.True(t, SkipValue(rc, m, Inputs{}, "same", false, now))
	later := now.AddDate(0, 0, 1)
	require.False(t, SkipValue(rc, m, Inputs{}, "same", false, later))
	require.True(t, SkipByMemory(m, "same", false))
	rc.Settings.RevaluationDays = 0
	require.True(t, SkipValue(rc, m, Inputs{}, "same", false, later))
	rc.Settings.RevaluationDays = 1
	m.State = "search_exhausted"
	require.True(t, SkipValue(rc, m, Inputs{}, "same", false, later))
}

func TestValueZeroAndCurrencyRules(t *testing.T) {
	rc := &RunContext{Retrieved: &Retrieved{}}
	rc.Retrieved.RecordSearch("web_search", true)
	rc.Retrieved.NextTurn()
	s := ValueSnapshot{Currency: "JPY"}
	p := ValueProposal{Currency: "JPY", Basis: "limited", Amount: "1", Limitation: "No exact offer", Scope: includedPart, Ownership: "personal", Adjustments: "Part of the bicycle"}
	_, err := CheckValue(p, s, rc)
	require.Error(t, err)
	s.Parent = &repo.ValueRelative{}
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
	p.Amount = "0"
	v, err := CheckValue(p, s, rc)
	require.NoError(t, err)
	text, err := ComposeJustification(v, types.DateFromString("2026-12-30"), "")
	require.NoError(t, err)
	require.Contains(t, text, "Included in its parent.")
	require.Contains(t, text, p.Adjustments)
	p.Scope = "standalone"
	p.Ownership = "employer"
	p.Amount = "1"
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
	p.Amount = "0"
	p.Adjustments = ""
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
	p.Adjustments = "Belongs to the workshop"
	v, err = CheckValue(p, s, rc)
	require.NoError(t, err)
	text, err = ComposeJustification(v, types.DateFromString("2026-12-30"), "")
	require.NoError(t, err)
	require.Contains(t, text, "Employer-owned: no personal resale value.")
	p.Currency = "USD"
	_, err = CheckValue(p, s, rc)
	require.Error(t, err)
}
