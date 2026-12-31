package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

func webSearch(ctx context.Context, rc *RunContext, args json.RawMessage) (out ToolOutput, err error) {
	defer func() { rc.Retrieved.RecordSearch(searchTool, err == nil) }()
	var a struct{ Query string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if err := rc.Guard.Check(a.Query); err != nil {
		return ToolOutput{}, err
	}
	hits, err := rc.Research.Search.Search(ctx, a.Query, 10)
	return ToolOutput{Value: hits}, err
}

func pageRead(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	page, err := readPage(ctx, rc, args)
	return ToolOutput{Value: page}, err
}

func readPage(ctx context.Context, rc *RunContext, args json.RawMessage) (sources.Page, error) {
	var a struct{ URL string }
	if err := json.Unmarshal(args, &a); err != nil {
		return sources.Page{}, err
	}
	rc.Retrieved.Attempted(a.URL)
	if err := rc.Guard.Check(a.URL); err != nil {
		return sources.Page{}, err
	}
	page, err := rc.Research.Reader.Read(ctx, a.URL)
	if errors.Is(err, httputil.ErrDestination) {
		rc.Retrieved.Deny(a.URL)
	}
	if err == nil {
		rc.Retrieved.Fetched(page.URL)
		rc.Retrieved.Linkable(a.URL)
		rc.Retrieved.Linkable(page.URL)
		recordPageLinks(rc, page)
	}
	return page, err
}

type pageTarget struct {
	URL  string `json:"url"`
	Text string `json:"text"`
}

var filePathPattern = regexp.MustCompile(`(?i)\.(pdf|zip|7z|tar|gz|tgz|exe|msi|dmg|pkg|deb|rpm|bin|img|iso|hex|uf2|fw|txt|md)$`)
var downloadTextPattern = regexp.MustCompile(`(?i)download|driver|firmware|manual`)

func pageTargets(links []sources.Link) []pageTarget {
	var groups [3][]pageTarget
	seen := map[string]bool{}
	for _, link := range links {
		if seen[link.URL] || utf8.RuneCountInString(link.URL) > 2048 {
			continue
		}
		u, err := url.Parse(link.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		seen[link.URL] = true
		group := 2
		if filePathPattern.MatchString(u.Path) {
			group = 0
		} else if downloadTextPattern.MatchString(link.Text) {
			group = 1
		}
		text := []rune(strings.Join(strings.Fields(link.Text), " "))
		groups[group] = append(groups[group], pageTarget{link.URL, string(text[:min(len(text), 80)])})
	}
	return slices.Concat(groups[:]...)
}

func filePageRead(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	page, err := readPage(ctx, rc, args)
	if err != nil {
		return ToolOutput{}, err
	}
	out := struct {
		sources.Page
		Targets []pageTarget `json:"links"`
	}{page, []pageTarget{}}
	// Keep the JSON structured even when escaped page text alone would
	// trigger boundedResult's opaque prefix fallback.
	targets := pageTargets(page.Links)
	budget := toolResultLimit
	if len(targets) > 0 {
		budget -= len(writerJSON(targets[0])) + 1
	}
	for _, field := range []*string{&out.Text, &out.Title} {
		for len(*field) > 0 && len(writerJSON(out)) > budget {
			r := []rune(*field)
			*field = string(r[:len(r)/2])
			out.Truncated = true
		}
	}
	remaining := toolResultLimit - len(writerJSON(out))
	for _, target := range targets {
		size := len(writerJSON(target)) + 1
		if size > remaining || len(out.Targets) == 60 {
			break
		}
		out.Targets = append(out.Targets, target)
		remaining -= size
	}
	return ToolOutput{Value: out}, nil
}

func recordPageLinks(rc *RunContext, page sources.Page) {
	if rc.Identity == nil {
		return
	}
	model := rc.Identity.Model
	title := modelMatch(model, page.Title)
	if title || modelMatch(model, page.Text) {
		rc.Retrieved.Mention(page.URL)
	}
	u, err := url.Parse(page.URL)
	if err != nil || !sources.PublicHost(u.Hostname()) || !sources.HostAllowed(u.Hostname(), allowedHosts(rc)) {
		return
	}
	heading := title || modelMatch(model, page.Heading)
	for _, link := range page.Links {
		rc.Retrieved.Linked(page.URL, link.URL, modelMatch(model, link.Context) || !link.HasAncestor && heading)
	}
}

func barcodeSources(rc *RunContext) []string {
	var names []string
	for _, name := range []string{"upcitemdb", "openfacts", "barcodespider", "discogs", "icecat"} {
		if enabled(rc, StageIdentify, name) {
			names = append(names, name)
		}
	}
	return names
}

func barcodeLookup(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ Barcode string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	code, valid := gtin.Parse(a.Barcode)
	if !valid {
		return ToolOutput{}, errors.New("invalid product barcode")
	}
	if err := rc.Guard.Check(code); err != nil {
		return ToolOutput{}, err
	}
	var matches []map[string]string
	var failures []error
	for _, name := range barcodeSources(rc) {
		if name == "icecat" {
			row, err := icecatRow(ctx, rc, code)
			if err != nil {
				if errors.Is(err, sources.ErrReservation) || errors.Is(err, ErrPrivateOutbound) || ctx.Err() != nil {
					return ToolOutput{}, err
				}
				failures = append(failures, err)
			}
			if row != nil {
				matches = append(matches, row)
			}
			continue
		}
		products, err := productlookup.LookupChecked(ctx, rc.Research.Barcode, code, []string{name})
		if err != nil {
			if errors.Is(err, sources.ErrReservation) || errors.Is(err, ErrPrivateOutbound) || ctx.Err() != nil {
				return ToolOutput{}, err
			}
			failures = append(failures, err)
		}
		for _, p := range products {
			row := map[string]string{"source": name}
			for field, value := range map[string]string{"name": p.Item.Name, brandField: p.Manufacturer, modelField: p.ModelNumber, "productBarcode": p.Barcode} {
				if value != "" && rc.Guard.Check(value) == nil {
					row[field] = value
					rc.Retrieved.AddLookup(name, field)
				}
			}
			matches = append(matches, row)
		}
	}
	if len(matches) == 0 {
		return ToolOutput{}, errors.Join(failures...)
	}
	return ToolOutput{Value: matches}, nil
}

// BindVIN keeps the vehicle identifier out of tool arguments and results.
// Call with the same guarded client used for this attempt's research.
func (r *Research) BindVIN(client *sources.Client, vin string) {
	r.decodeVIN = nil
	if client != nil && sources.ValidVIN(vin) {
		r.decodeVIN = func(ctx context.Context, access sources.VINAccess) (sources.VINRecord, error) {
			return sources.DecodeVIN(ctx, client, vin, access)
		}
	}
}

func vinAccess(rc *RunContext) sources.VINAccess {
	return sources.VINAccess{Enabled: enabled(rc, StageIdentify, "nhtsa"), Serials: rc.Model != nil && rc.Model.Allows(serialClass), Identifiers: rc.Caller.IdentifierAccess && rc.Caller.CredentialKind != "workload"}
}

func vinDecode(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	access := vinAccess(rc)
	if !access.Enabled || !access.Serials || !access.Identifiers {
		return ToolOutput{}, ErrPrivateOutbound
	}
	record, err := rc.Research.decodeVIN(ctx, access)
	if err != nil {
		return ToolOutput{}, err
	}
	if record.Make != "" {
		rc.Retrieved.AddLookup("nhtsa", brandField)
	}
	if record.Model != "" {
		rc.Retrieved.AddLookup("nhtsa", modelField)
	}
	return ToolOutput{Value: record}, nil
}
