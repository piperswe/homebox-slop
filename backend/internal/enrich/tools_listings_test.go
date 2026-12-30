package enrich

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

type fixtureListings struct {
	name  string
	rows  []sources.Listing
	err   error
	calls int
}

func (f *fixtureListings) Name() string { return f.name }
func (f *fixtureListings) Kind() string { return "asking" }
func (f *fixtureListings) Search(context.Context, string, int) ([]sources.Listing, error) {
	f.calls++
	return f.rows, f.err
}

func TestListingsEvidence(t *testing.T) {
	_, d, rc := stageFixture(t)
	d.Tools = []string{"listings_search"}
	rc.Guard = NewGuard("PRIVATE123", "", "", "", nil, nil)
	row := sources.Listing{Source: "ebay", Kind: "asking", Title: "Lamp", URL: "https://www.ebay.com/itm/123456789012", Currency: "USD", AmountMinor: 29, Exponent: 2}
	f := &fixtureListings{name: "ebay", rows: []sources.Listing{row}}
	for _, v := range []string{"PRIVATE123", strings.Repeat("x", 60000)} {
		bad := row
		bad.Title = v
		f.rows = append(f.rows, bad)
	}
	for _, v := range []string{"https://www.ebay.com/sch/i.html", "https://user@www.ebay.com/itm/123456789012", row.URL + "?token=key", "https://other.example/itm/123456789012"} {
		bad := row
		bad.URL = v
		f.rows = append(f.rows, bad)
	}
	failed := &fixtureListings{name: "pricecharting", err: context.Canceled}
	rc.Research.Listings = []sources.ListingSource{failed, f}
	for _, name := range []string{f.name, failed.name} {
		rc.Settings.Sources[name] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"value"}}
	}
	require.Empty(t, ToolsFor(d, rc))
	d.Stage = StageValue
	tools := ToolsFor(d, rc)
	require.Len(t, tools, 1)
	run := tools[0].Run
	_, err := run(t.Context(), rc, []byte(`{"query":"PRIVATE123"}`))
	require.ErrorIs(t, err, ErrPrivateOutbound)
	require.Zero(t, f.calls)
	_, err = run(t.Context(), rc, []byte(`{"query":"lamp"}`))
	require.ErrorIs(t, err, context.Canceled)
	failed.err = repo.ErrEnrichInvalid
	out, err := run(t.Context(), rc, []byte(`{"query":"lamp"}`))
	require.NoError(t, err)
	require.Contains(t, string(writerJSON(out.Value)), `"amount":"0.29"`)
	require.Len(t, rc.Retrieved.listings, 1)
	require.False(t, rc.Retrieved.SuccessfulSearch())
	for h := range rc.Retrieved.listings {
		require.Regexp(t, "^L[0-9a-f]{8}$", h)
		_, ok := rc.Retrieved.Listing(h)
		require.False(t, ok)
		rc.Retrieved.NextTurn()
		require.True(t, rc.Retrieved.SuccessfulSearch())
		got, ok := rc.Retrieved.Listing(h)
		require.True(t, ok)
		require.Equal(t, row, got)
		other := &Retrieved{}
		require.NotEqual(t, h, other.AddListing(row))
		other.NextTurn()
		_, ok = other.Listing(h)
		require.False(t, ok)
	}
}

func TestListingRunnerAndEmptySearch(t *testing.T) {
	m, d, rc := stageFixture(t, callTool(listingsTool, `{"query":"lamp"}`), submitTurn())
	d.Tools = []string{listingsTool}
	d.Stage = StageValue
	rc.Settings.Sources["ebay"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"value"}}
	f := &fixtureListings{name: "ebay"}
	r := NewRunner(Deps{Writer: &Writer{}, Listings: map[string]func(ListingConfig) sources.ListingSource{
		"ebay": func(c ListingConfig) sources.ListingSource {
			require.NotNil(t, c.Client)
			require.NotNil(t, c.Tokens)
			require.Equal(t, "EBAY_US", c.Marketplace)
			return f
		},
	}})
	var err error
	rc.Research, err = r.research(rc, d.Stage, "")
	require.NoError(t, err)
	require.Zero(t, f.calls)
	result, _, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, StateVerified, result.State)
	require.Equal(t, 1, f.calls)
	require.True(t, rc.Retrieved.SuccessfulSearch())
}

func TestListingSearchRefusals(t *testing.T) {
	_, _, rc := stageFixture(t)
	f := &fixtureListings{name: "ebay"}
	rc.Research.Listings = []sources.ListingSource{f}
	rc.Settings.Sources[f.name] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"value"}}
	for _, cause := range []error{sources.ErrReservation, sources.ErrBusy, repo.ErrLeaseLost, context.DeadlineExceeded} {
		f.err = cause
		_, err := listingsSearch(t.Context(), rc, []byte(`{"query":"lamp"}`))
		require.ErrorIs(t, err, cause)
	}
	rc.Retrieved.NextTurn()
	require.False(t, rc.Retrieved.SuccessfulSearch())
}
