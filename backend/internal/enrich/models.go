package enrich

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/productlookup"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

// Models resolves a stage's effective profile for each fresh conversation.
type Models interface {
	For(ctx context.Context, gid, uid uuid.UUID, feature, override string, escalate bool) (Model, string, error)
}

type models struct{ rt *ai.Runtime }

// NewModels uses the published collection configuration, including inherited assignments.
func NewModels(rt *ai.Runtime) Models { return models{rt} }

var errStageOff = errors.New("stage_off")

func (m models) For(ctx context.Context, gid, uid uuid.UUID, feature, override string, escalate bool) (Model, string, error) {
	snap, err := m.rt.Resolve(ctx, ai.Scope{Group: gid, Actor: uid})
	if err != nil {
		return nil, "", err
	}
	a := snap.Settings.Assignments[feature]
	if a.Mode == ai.ModeDefault {
		a = snap.Settings.Assignments[ai.FeatureEnrichDefault]
	}
	if a.Mode == ai.ModeDisabled {
		return nil, "", errStageOff
	}
	if a.Mode != ai.ModeAssigned || a.Profile == "" {
		return nil, "", ErrNoModel
	}
	if escalate {
		if len(a.Alternatives) == 0 || a.Alternatives[0] == override {
			return nil, "", ErrNoModel
		}
		override = a.Alternatives[0]
	}
	binding, err := snap.Lookup(ctx, feature, override)
	if err != nil {
		return nil, "", err
	}
	return binding, binding.Profile().ID, nil
}

type sourceKeys struct{ rc *RunContext }

func (k sourceKeys) Secret(ctx context.Context, name string) (string, error) {
	rc := k.rc
	raw, ok, err := rc.Repos.Enrich.Secret(ctx, rc.GroupID, name)
	if err != nil || !ok {
		return "", err
	}
	value, err := rc.Runtime.Reveal([]byte(rc.GroupID.String()+"/"+name), raw)
	return string(value), err
}

func (r *Runner) research(rc *RunContext, stage Stage, vin string) (Research, error) {
	opts := map[string]map[string]string{}
	for name, s := range rc.Settings.Sources {
		opts[name] = s.Options
	}
	client := sources.NewPublicClient(30*time.Second, 8<<20, rc.Guard, rc.Meter(), opts)
	keys := sourceKeys{rc}
	var browser *sources.BrowserRun
	if enabled(rc, stage, "browser_run") {
		browser = &sources.BrowserRun{Client: client, Secrets: keys, AccountID: opts["browser_run"]["account_id"]}
	}
	cfg := r.d.Barcode
	reader := sources.NewReader(client, browser)
	research := Research{Archive: client, Reader: reader, Barcode: productlookup.Config{Client: client, Secrets: keys, Discogs: cfg.TokenDiscogs, Barcodespider: cfg.TokenBarcodespider, OpenFoodFactsContact: cfg.OpenFoodFactsContact}}
	if stage == StageValue {
		for name, newSource := range r.d.Listings {
			if !enabled(rc, stage, name) {
				continue
			}
			marketplace := opts[name]["marketplace"]
			if name == "ebay" && marketplace == "" {
				marketplace = "EBAY_US"
			}
			research.Listings = append(research.Listings, newSource(ListingConfig{
				Client: client, Tokens: &r.tokens, GroupID: rc.GroupID, Marketplace: marketplace,
				Credentials: func(ctx context.Context) (map[string]string, string, error) {
					return keys.listingCredentials(ctx, name, cfg.TokenDiscogs)
				},
			}))
		}
	}
	if fixture := sources.FixtureSearch(); fixture != nil && rc.Settings.SearchBackend == fixture.Name() {
		research.Search = fixture
	} else if rc.Settings.SearchBackend == "kagi" {
		research.Search = sources.NewKagi(client, keys)
	} else {
		research.Search = sources.NewExa(client, keys)
	}
	if stage == StageIdentify && rc.Model != nil && rc.Caller.IdentifierAccess && rc.Caller.CredentialKind != "workload" && rc.Model.Allows("serials") && enabled(rc, stage, "nhtsa") {
		research.BindVIN(client, vin)
	}
	if stage == StageDocuments || stage == StageDrivers || stage == StageWarranty || stage == StageGarage {
		parent := filepath.Join(stagingRoot(), rc.RunID.String())
		if err := os.MkdirAll(parent, 0700); err != nil {
			return Research{}, err
		}
		dir, err := os.MkdirTemp(parent, "attempt-")
		if err != nil {
			return Research{}, err
		}
		rc.Stager = sources.NewStager(dir, client, reader, rc.Settings.MaxFileBytes, rc.Settings.MaxItemBytes)
	}
	return research, nil
}

func stagingRoot() string { return filepath.Join(os.TempDir(), "homebox-enrich") }

func cleanStaging(root string, now time.Time) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && info.ModTime().Before(now.Add(-24*time.Hour)) {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

func (rc *RunContext) carryDownloads(prev *RunContext) {
	if prev == nil || rc.Stager == nil {
		return
	}
	rc.Retrieved.CarryDenied(prev.Retrieved)
	rc.Stager.Carry(prev.Stager)
	for _, refusal := range rc.Stager.Refusals() {
		if rc.Guard.Check(refusal.URL) == nil {
			rc.Retrieved.Linkable(refusal.URL)
		}
	}
}

// ListingConfig binds a provider to one guarded attempt. Credential reads stay lazy.
type ListingConfig struct {
	Client      sources.Requester
	Tokens      *sources.TokenCache
	GroupID     uuid.UUID
	Marketplace string
	Credentials func(context.Context) (map[string]string, string, error)
}

func (k sourceKeys) listingCredentials(ctx context.Context, name, operatorDiscogs string) (map[string]string, string, error) {
	rc := k.rc
	names := sources.Credentials(name)
	sealed, gen, err := rc.Repos.Enrich.SourceSecretSet(ctx, rc.GroupID, names)
	if err != nil {
		return nil, "", err
	}
	values := make(map[string]string, len(names))
	for _, key := range names {
		raw, ok := sealed[key]
		if !ok {
			if key == "discogs" && operatorDiscogs != "" {
				values[key] = operatorDiscogs
				continue
			}
			return nil, "", errors.New("missing source credentials")
		}
		value, err := rc.Runtime.Reveal([]byte(rc.GroupID.String()+"/"+key), raw)
		if err != nil {
			return nil, "", err
		}
		values[key] = string(value)
	}
	return values, gen, nil
}
