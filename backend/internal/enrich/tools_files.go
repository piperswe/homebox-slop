package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

func allowedHosts(rc *RunContext) []string {
	return slices.Concat(rc.Settings.TrustedDomains, rc.Settings.ApprovedArchives)
}

func modelMatch(model, text string) bool {
	split := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	words := strings.FieldsFunc(strings.ToLower(text), split)
	tokens := strings.FieldsFunc(strings.ToLower(model), split)
	if len(tokens) == 0 {
		return false
	}
	for i := 0; i+len(tokens) <= len(words); i++ {
		if slices.Equal(tokens, words[i:i+len(tokens)]) {
			return true
		}
	}
	return false
}

func download(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ URL, Expect, Category, Title string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if err := rc.Guard.Check(a.URL); err != nil {
		return ToolOutput{}, err
	}
	rc.Retrieved.Attempted(a.URL)
	f, err := rc.Stager.DownloadFor(ctx, a.URL, a.Expect, allowedHosts(rc), a.Category, a.Title)
	if err != nil {
		if errors.Is(err, httputil.ErrDestination) {
			rc.Retrieved.Deny(a.URL)
			return ToolOutput{}, err
		}
		if errors.Is(err, ErrPrivateOutbound) || errors.Is(err, sources.ErrReservation) || ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return ToolOutput{}, err
		}
		refusals := rc.Stager.Refusals()
		if len(refusals) == 0 {
			return ToolOutput{}, err
		}
		refusal := refusals[len(refusals)-1]
		rc.Retrieved.Linkable(a.URL)
		sentence := refusal.Code.Sentence(refusal.Host)
		if rc.Guard.Check(sentence) != nil {
			sentence = "The download failed"
		}
		return ToolOutput{Value: map[string]string{"refused": sentence}}, nil
	}
	for _, u := range []string{f.URL, f.FinalURL} {
		rc.Retrieved.Linkable(u)
		if rc.Identity != nil && (modelMatch(rc.Identity.Model, f.Preview) || f.ServerFilename && modelMatch(rc.Identity.Model, f.Filename)) {
			rc.Retrieved.Mention(u)
		}
	}
	out := map[string]any{"handle": f.Handle, "kind": f.Kind, "size": f.Size, "sha256": f.SHA256}
	for k, v := range map[string]string{"filename": f.Filename, "preview": f.Preview, "finalUrl": f.FinalURL} {
		if rc.Guard.Check(v) == nil {
			out[k] = v
		}
	}
	return ToolOutput{Value: out}, nil
}

func archiveFind(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct{ URL string }
	if err := json.Unmarshal(args, &a); err != nil {
		return ToolOutput{}, err
	}
	if err := rc.Guard.Check(a.URL); err != nil {
		return ToolOutput{}, err
	}
	snap, found, err := sources.FindSnapshot(ctx, rc.Research.Archive, a.URL)
	if err != nil {
		return ToolOutput{}, err
	}
	out := map[string]any{"found": found}
	if found {
		for k, v := range map[string]string{"archivedUrl": snap.ArchivedURL, "rawUrl": snap.RawURL, "timestamp": snap.Timestamp} {
			if rc.Guard.Check(v) == nil {
				out[k] = v
			}
		}
	}
	return ToolOutput{Value: out}, nil
}

func icecatRow(ctx context.Context, rc *RunContext, code string) (map[string]string, error) {
	cfg := rc.Research.Barcode
	if cfg.Secrets == nil {
		return nil, nil
	}
	user, err := cfg.Secrets.Secret(ctx, "icecat")
	if err != nil || user == "" {
		return nil, err
	}
	p, ok, err := sources.LookupIcecat(ctx, cfg.Client, user, code)
	if err != nil || !ok {
		return nil, err
	}
	row := map[string]string{"source": "icecat"}
	for field, value := range map[string]string{"name": p.Name, brandField: p.Brand, modelField: p.ProductCode, "category": p.Category} {
		if value != "" && rc.Guard.Check(value) == nil {
			row[field] = value
			if field == brandField || field == modelField {
				rc.Retrieved.AddLookup("icecat", field)
			}
		}
	}
	return row, nil
}
