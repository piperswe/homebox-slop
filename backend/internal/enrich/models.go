package enrich

import (
	"context"
	"errors"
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
	value, err := rc.Runtime.Unseal([]byte(rc.GroupID.String()+"/"+name), raw)
	return string(value), err
}

func (r *Runner) research(rc *RunContext, stage Stage, vin string) Research {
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
	research := Research{Reader: sources.NewReader(client, browser), Barcode: productlookup.Config{Client: client, Secrets: keys, Discogs: cfg.TokenDiscogs, Barcodespider: cfg.TokenBarcodespider, OpenFoodFactsContact: cfg.OpenFoodFactsContact}}
	if rc.Settings.SearchBackend == "kagi" {
		research.Search = sources.NewKagi(client, keys)
	} else {
		research.Search = sources.NewExa(client, keys)
	}
	if stage == StageIdentify && rc.Model != nil && rc.Caller.IdentifierAccess && rc.Caller.CredentialKind != "workload" && rc.Model.Allows("serials") && enabled(rc, stage, "nhtsa") {
		research.BindVIN(client, vin)
	}
	return research
}
