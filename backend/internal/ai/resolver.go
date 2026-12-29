package ai

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Open constructs the resolver before any indexing worker starts. A legacy
// deployment with no managed collections needs no database reads on requests.
func Open(ctx context.Context, db *sql.DB, cfg *config.Config, path string, limits *embed.InferenceLimits, check IndexCheck) (*Runtime, error) {
	policy, err := LoadPolicy(path)
	if err != nil {
		return nil, err
	}
	var managed bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ai_settings WHERE active_revision>0 OR pending_revision>0)").Scan(&managed); err != nil {
		return nil, err
	}
	rt := NewRuntime(NewStore(db, policy), limits)
	rt.legacyOnly = !policy.Enabled && !managed
	rt.deployment = LegacySettings(cfg)
	rt.robust = cfg.Search.Embedding.RobustSearch()
	rt.index = check
	rt.legacyEndpoints = legacyEndpoints(cfg, rt.deployment)
	return rt, nil
}

// Deployment returns the sanitized migration preview.
func (rt *Runtime) Deployment() Deployment { return rt.deployment }

// ManagedOnly permits a database fallback during initial embedding setup.
func (rt *Runtime) ManagedOnly() bool { return rt != nil && rt.policy.ManagedOnly }

// Limits returns the admission pool shared by legacy and managed calls.
func (rt *Runtime) Limits() *embed.InferenceLimits { return rt.limits }

func (rt *Runtime) available(f string) bool {
	switch f {
	case FeatureSearch:
		return rt.deployment.Driver == embeddingDriver
	case FeaturePhotos, FeatureRegions:
		return rt.deployment.Driver == embeddingDriver && rt.deployment.Experimental
	case FeatureRerank:
		return rt.deployment.Driver == embeddingDriver && rt.robust
	}
	return true
}
func (rt *Runtime) hasLegacy(f string) bool {
	for _, r := range rt.deployment.Routes {
		if r.Feature == f && r.Available {
			return true
		}
	}
	return false
}

func legacyEndpoints(c *config.Config, d Deployment) map[string]string {
	out := map[string]string{}
	e := c.Search.Embedding
	for _, r := range d.Routes {
		m := config.CaptureModel{Provider: r.Provider, Model: r.Model, Vision: r.Vision}
		var endpoint string
		switch r.Feature {
		case FeatureSearch:
			t, _ := embed.EffectiveTextSettings(e)
			endpoint = t.Endpoint
		case FeatureTags:
			endpoint, _ = e.DecisionEndpoint(m)
		case FeatureInvoice, FeatureOdometer:
			endpoint = config.OpenRouterCaptureEndpoint
			if m.Provider == providerWorkers {
				endpoint, _, _ = e.WorkersAICaptureEndpoint(m)
			}
		case FeatureRerank:
			endpoint = e.EffectiveRerank().RobustRerankEndpoint
		case FeaturePhotos:
			endpoint = e.ImageEndpoint
			if r.Provider == providerGemini {
				endpoint = "https://openrouter.ai/api/v1/embeddings"
			}
		case FeatureRegions:
			endpoint = e.ImageRegionEndpoint
		}
		if r.Provider == providerWorkers && (r.Feature == FeaturePhotos || r.Feature == FeatureRegions || r.Feature == FeatureRerank) {
			endpoint, _, _ = e.WorkersAIEndpoint(r.Model)
		}
		out[r.Feature+"/"+r.Model] = endpoint
	}
	return out
}

// Migration returns candidate profiles referencing only operator-approved
// deployment handles or explicitly authorized keyless endpoints.
func (rt *Runtime) Migration(scope Scope) (Settings, []string) {
	s := Settings{Assignments: map[string]Assignment{}}
	blocked := []string{}
	for _, r := range rt.deployment.Routes {
		if !r.Available {
			continue
		}
		if !rt.importRoute(scope, &s, r) {
			blocked = append(blocked, r.Feature+"/"+r.Model)
		}
	}
	return s, blocked
}

func (rt *Runtime) legacyData(r LegacyRoute, req Requirement) []string {
	fields := slices.Clone(req.Data)
	if r.Feature == FeatureSearch || r.Feature == FeatureRerank || r.Feature == FeaturePhotos {
		fields = slices.DeleteFunc(fields, func(s string) bool {
			return s == "serials" || (s == "notes" && rt.deployment.Experimental) || (s == "entityType" && !rt.deployment.Experimental)
		})
	}
	return fields
}

func (rt *Runtime) importRoute(scope Scope, s *Settings, r LegacyRoute) bool {
	req, ok := requirement(r.Feature)
	if !ok || !rt.available(r.Feature) {
		return false
	}
	for _, g := range rt.policy.Grants {
		if _, err := rt.policy.grant(scope.Group, g.ID); err != nil || g.Provider != r.Provider || !slices.Contains(g.Features, r.Feature) {
			continue
		}
		if g.Source != sourceHandle && (g.Source != sourceKeyless || r.Credential != "none") {
			continue
		}
		c := Connection{ID: g.ID, Name: g.ID, Grant: g.ID, Timeout: g.Timeout, Attempts: g.Attempts, Concurrency: g.Concurrency, Enabled: true}
		if !c.permits(g, r.Model) {
			continue
		}
		p := Profile{ID: "legacy-" + digest([]string{r.Feature, r.Model})[:16], Name: r.Model, Connection: g.ID, Model: r.Model, Operation: req.Operations[0]}
		fields := rt.legacyData(r, req)
		switch r.Feature {
		case FeatureSearch:
			p.OmitDimensions, p.Threshold = !r.RequestDimensions, r.MinScore
			p.QueryPrefix, p.Dimensions, p.BatchSize = r.QueryPrefix, r.Dimensions, r.BatchSize
		case FeaturePhotos:
			p.Dimensions, p.CrossModal, p.Joint = r.Dimensions, r.CrossModal, r.Joint
		case FeatureRegions:
			p.Regions = 4
		case FeatureRerank:
			p.Candidates = 50
		case FeatureTags:
			p.Vision = r.Vision
			p.Daily = rt.deployment.TagLimit
			if !r.Vision {
				fields = slices.DeleteFunc(fields, func(s string) bool { return s == FeaturePhotos })
			}
		case FeatureInvoice, FeatureOdometer:
			if !r.Vision {
				continue
			}
			zero := float64(0)
			p.Temperature = &zero
			p.OutputLimit = 2400
			p.OutputMode = "json_schema"
		}
		b := Binding{route: route{grant: g, profile: p}}
		endpoint, err := b.endpoint()
		if err != nil || endpoint != rt.legacyEndpoints[r.Feature+"/"+r.Model] || validateOptions(p, g) != nil {
			continue
		}
		if slices.ContainsFunc(fields, func(f string) bool { return !slices.Contains(g.Data, f) }) {
			continue
		}
		if _, ok := s.connection(c.ID); !ok {
			s.Connections = append(s.Connections, c)
		}
		s.Profiles = append(s.Profiles, p)
		a := s.Assignments[r.Feature]
		if a.Profile == "" {
			a = Assignment{Mode: ModeAssigned, Profile: p.ID, Data: fields}
		} else {
			a.Alternatives = append(a.Alternatives, p.ID)
		}
		s.Assignments[r.Feature] = a
		return true
	}
	return false
}

// SaveDraft makes inherited profiles available for synthetic testing without
// converting the owner's selection into an explicit assignment. Publication
// resolves the selection again against the current deployment and policy.
func (rt *Runtime) SaveDraft(ctx context.Context, scope Scope, expected int64, draft Settings) (int64, error) {
	selections := draft.Assignments
	draft.Assignments = maps.Clone(selections)
	expanded, err := rt.inherit(scope, draft)
	if err != nil {
		return 0, err
	}
	expanded.Assignments = selections
	return rt.Store.SaveDraft(ctx, scope, expected, expanded)
}

func (rt *Runtime) inherit(scope Scope, draft Settings) (Settings, error) {
	for f, a := range draft.Assignments {
		if a.Mode != ModeInherited {
			continue
		}
		s, blocked := rt.Migration(scope)
		for _, v := range blocked {
			if strings.HasPrefix(v, f+"/") {
				return Settings{}, ErrPolicy
			}
		}
		inherited, ok := s.Assignments[f]
		if !ok {
			return Settings{}, ErrPolicy
		}
		for _, id := range append([]string{inherited.Profile}, inherited.Alternatives...) {
			p, _ := s.profile(id)
			c, _ := s.connection(p.Connection)
			if prior, ok := draft.connection(c.ID); !ok {
				draft.Connections = append(draft.Connections, c)
			} else if prior.Grant != c.Grant {
				return Settings{}, ErrPolicy
			}
			if prior, ok := draft.profile(id); !ok {
				draft.Profiles = append(draft.Profiles, p)
			} else if digest(prior) != digest(p) {
				return Settings{}, ErrPolicy
			}
		}
		draft.Assignments[f] = inherited
	}
	return draft, nil
}

// Snapshot binds all feature lookups to a single immutable revision.
type Snapshot struct {
	Managed  bool
	Revision int64
	Settings Settings
	rt       *Runtime
	scope    Scope
	disabled []string
	pending  bool
	lease    string
}

// Resolve never restores broader legacy permissions on database or policy failure.
func (rt *Runtime) Resolve(ctx context.Context, scope Scope) (Snapshot, error) {
	if rt == nil || rt.legacyOnly {
		return Snapshot{}, nil
	}
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return Snapshot{Managed: true}, err
	}
	snap := Snapshot{Managed: st.ActiveRevision != 0, Revision: st.ActiveRevision, Settings: st.Active, rt: rt, scope: scope, disabled: st.Disabled}
	if snap.Managed && (!rt.policy.Enabled || rt.policy.Offline) {
		return snap, ErrPolicy
	}
	return snap, nil
}

// Lookup authorizes the default or an explicitly allowed task alternative.
//
// A stage that follows the enrichment default is served under that default's
// approval and evidence, with the data limited to the stage's own classes.
func (s Snapshot) Lookup(ctx context.Context, f, id string) (Binding, error) {
	a, stage := s.Settings.Assignments[f], ""
	if a.Mode == ModeDefault && enrichStage(f) {
		stage, f = f, FeatureEnrichDefault
		a = s.Settings.Assignments[f]
	}
	if !s.Managed || a.Mode != ModeAssigned || !s.rt.available(f) {
		return Binding{}, ErrPolicy
	}
	if id == "" {
		id = a.Profile
	}
	if id != a.Profile && !slices.Contains(a.Alternatives, id) {
		return Binding{}, ErrPolicy
	}
	b, err := s.rt.binding(s.scope, s.Settings, s.Revision, f, id)
	if err != nil {
		return Binding{}, err
	}
	if f == FeatureSearch {
		space := s.Settings.Spaces[f]
		// Deployment preprocessing may change across restarts. Do not
		// silently run a different renderer under an existing approval.
		if space.Fingerprint != digest([]any{b.fingerprint(), space.LegacyText, s.rt.deployment.Experimental, s.rt.deployment.Recommended}) {
			return Binding{}, ErrPolicy
		}
	}
	b.pending, b.lease = s.pending, s.lease
	b.reactivate = s.pending && slices.Contains(s.Settings.Reactivate, b.connection.ID)
	if slices.Contains(s.disabled, b.connection.ID) && !b.reactivate || s.Settings.Approvals[f+"/"+id] != b.FlowID() {
		return Binding{}, ErrPolicy
	}
	if err := b.ready(ctx, s.rt.db); err != nil {
		return Binding{}, err
	}
	if stage != "" {
		if b, err = b.narrow(stage); err != nil {
			return Binding{}, err
		}
	}
	return b, b.check(ctx)
}

const embeddingDriver = "embedding"

// LegacyOnly allows startup to skip the management workers and keep legacy hot paths intact.
func (rt *Runtime) LegacyOnly() bool { return rt == nil || rt.legacyOnly }

// inheriting lists, in order, the stages that follow the enrichment default.
func (s Settings) inheriting() []string {
	stages := []string{}
	for _, stage := range EnrichFeatures() {
		if s.Assignments[stage].Mode == ModeDefault {
			stages = append(stages, stage)
		}
	}
	slices.Sort(stages)
	return stages
}

// effective reports whether a feature has a model behind it, directly or
// through the enrichment default.
func (s Settings) effective(feature string) bool {
	switch s.Assignments[feature].Mode {
	case ModeAssigned:
		return true
	case ModeDefault:
		return enrichStage(feature) && s.Assignments[FeatureEnrichDefault].Mode == ModeAssigned
	}
	return false
}

// narrow limits a binding approved for the enrichment default to one stage's row.
func (b Binding) narrow(stage string) (Binding, error) {
	r, _ := requirement(stage)
	b.data = slices.DeleteFunc(slices.Clone(b.data), func(class string) bool { return !slices.Contains(r.Data, class) })
	if !b.validEnrichData(stage) {
		return Binding{}, ErrPolicy
	}
	return b, nil
}
