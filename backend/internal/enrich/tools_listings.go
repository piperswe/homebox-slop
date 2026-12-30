package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

func listingNames(rc *RunContext) []string {
	var names []string
	for _, src := range rc.Research.Listings {
		if enabled(rc, StageValue, src.Name()) {
			names = append(names, src.Name())
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

type listingOutput struct {
	Handle    string `json:"handle"`
	Source    string `json:"source"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Condition string `json:"condition"`
	Amount    string `json:"amount"`
	Currency  string `json:"currency"`
	URL       string `json:"url"`
}

func listingsSearch(ctx context.Context, rc *RunContext, args json.RawMessage) (out ToolOutput, err error) {
	defer func() { rc.Retrieved.RecordSearch(listingsTool, err == nil) }()
	var a struct{ Query, Source string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if err := rc.Guard.Check(a.Query); err != nil {
		return ToolOutput{}, err
	}
	names := listingNames(rc)
	if a.Query == "" || rc.PhaseOne || len(names) == 0 || a.Source != "" && !slices.Contains(names, a.Source) {
		return ToolOutput{}, errors.New("invalid listing request")
	}
	if a.Source != "" {
		names = []string{a.Source}
	}
	var records []sources.Listing
	successes := 0
	for _, name := range names {
		index := slices.IndexFunc(rc.Research.Listings, func(src sources.ListingSource) bool { return src.Name() == name })
		src := rc.Research.Listings[index]
		if err := ctx.Err(); err != nil {
			return ToolOutput{}, err
		}
		rows, err := src.Search(ctx, a.Query, 10)
		if err != nil {
			if stopResearch(listingsTool, err) || errors.Is(err, ErrPrivateOutbound) {
				return ToolOutput{}, err
			}
			continue
		}
		successes++
		for _, row := range rows[:min(10, len(rows))] {
			if row.Source == name && row.Kind == src.Kind() && row.SafeForModel(rc.Guard) {
				records = append(records, row)
			}
		}
	}
	if successes == 0 {
		return ToolOutput{}, errors.New("listing sources failed")
	}
	return ToolOutput{Value: listingResults(rc, records)}, nil
}

func listingResults(rc *RunContext, records []sources.Listing) []listingOutput {
	result := []listingOutput{}
	remaining := toolResultLimit - 2
	for _, row := range records {
		entry := listingOutput{"L00000000", row.Source, row.Kind, row.Title, row.Condition, row.Amount(), row.Currency, row.URL}
		size := len(writerJSON(entry))
		if len(result) > 0 {
			size++
		}
		if size > remaining {
			break
		}
		entry.Handle = rc.Retrieved.AddListing(row)
		remaining -= size
		result = append(result, entry)
	}
	return result
}
