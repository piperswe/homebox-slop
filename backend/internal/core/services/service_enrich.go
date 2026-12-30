package services

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// ErrEnrichForbidden means the authenticated caller cannot perform this action.
var ErrEnrichForbidden = errors.New("enrichment access denied")

// EnrichCaller carries trusted request authorization, never request body fields.
// CableRead includes read-only access. Initiator.CableAccess means write access.
type EnrichCaller struct {
	GroupID   uuid.UUID
	Initiator repo.EnrichInitiator
	CableRead bool
}

func (c EnrichCaller) identifiers() bool {
	return c.Initiator.CredentialKind != "workload" && c.Initiator.IdentifierAccess
}
func (c EnrichCaller) cables() bool { return c.CableRead || c.Initiator.CableAccess }

// StartInput selects the items and optional stage restrictions.
type StartInput struct {
	ItemIDs  []uuid.UUID           `json:"itemIds"`
	Explicit bool                  `json:"explicit"`
	DryRun   bool                  `json:"dryRun"`
	Silent   bool                  `json:"silent"`
	Force    bool                  `json:"force"`
	Stages   []spec.Stage          `json:"stages"`
	Profiles map[spec.Stage]string `json:"profiles"`
}

// Estimate reports the configured upper bound without exposing profile names.
type Estimate struct {
	Items         int          `json:"items"`
	Skipped       int          `json:"skipped"`
	Stages        []spec.Stage `json:"stages"`
	PerItemMicros int64        `json:"perItemMicros"`
	CeilingMicros int64        `json:"ceilingMicros"`
	Unlimited     bool         `json:"unlimited"`
	Unpriced      []spec.Stage `json:"unpriced"`
	Blocked       string       `json:"blocked"`
}

// EnrichService mediates collection access and projects all worker data.
type EnrichService struct {
	now           func() time.Time
	repos         *repo.AllRepos
	rt            *ai.Runtime
	writer        *enrich.Writer
	barcode       config.BarcodeAPIConf
	send          EnrichSender
	garageStopped bool
}

// NewEnrichService uses the same runtime and repository ledger as the runner.
func NewEnrichService(repos *repo.AllRepos, rt *ai.Runtime, barcode config.BarcodeAPIConf, send EnrichSender, options ...enrich.WriterOptions) *EnrichService {
	return &EnrichService{garageStopped: len(options) > 0 && options[0].GarageEmergencyStop, now: time.Now, repos: repos, rt: rt, writer: enrich.NewWriter(repos, options...), barcode: barcode, send: send}
}

func (s *EnrichService) member(ctx context.Context, c EnrichCaller) error {
	ok, err := s.repos.Groups.IsMember(ctx, c.GroupID, c.Initiator.UserID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrEnrichForbidden
	}
	return nil
}
func (s *EnrichService) owner(ctx context.Context, c EnrichCaller) error {
	ok, err := s.repos.Groups.IsOwnerOf(ctx, c.Initiator.UserID, c.GroupID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrEnrichForbidden
	}
	return nil
}

func (s *EnrichService) selection(ctx context.Context, c EnrichCaller, in StartInput) (repo.EnrichBatchCreate, error) {
	b := repo.EnrichBatchCreate{ItemIDs: in.ItemIDs, Explicit: in.Explicit, DryRun: in.DryRun, Silent: in.Silent, Force: in.Force}
	if err := s.member(ctx, c); err != nil {
		return b, err
	}
	for _, stage := range in.Stages {
		b.Stages = append(b.Stages, string(stage))
	}
	if len(in.Profiles) == 0 {
		return b, nil
	}
	if !in.DryRun {
		return b, fmt.Errorf("%w: profiles require a dry run", repo.ErrEnrichInvalid)
	}
	if err := s.owner(ctx, c); err != nil {
		return b, err
	}
	b.Profiles = map[string]string{}
	for stage, profile := range in.Profiles {
		d, ok := enrich.Lookup(stage)
		if !ok || d.Run != nil || profile == "" {
			return b, fmt.Errorf("%w: invalid profile stage", repo.ErrEnrichInvalid)
		}
		if _, _, err := enrich.NewModels(s.rt).For(ctx, c.GroupID, c.Initiator.UserID, d.Feature, profile, false); err != nil {
			return b, fmt.Errorf("%w: unavailable profile for %s", repo.ErrEnrichInvalid, stage)
		}
		b.Profiles[string(stage)] = profile
	}
	return b, nil
}

// Start freezes a member's selection after checking Identify is usable.
func (s *EnrichService) Start(ctx context.Context, c EnrichCaller, in StartInput) (repo.EnrichBatch, error) {
	b, err := s.selection(ctx, c, in)
	if err != nil {
		return repo.EnrichBatch{}, err
	}
	if _, _, err := enrich.NewModels(s.rt).For(ctx, c.GroupID, c.Initiator.UserID, ai.FeatureEnrichIdentify, in.Profiles[spec.StageIdentify], false); err != nil {
		return repo.EnrichBatch{}, enrich.ErrNoModel
	}
	return s.repos.Enrich.CreateBatch(ctx, c.GroupID, c.Initiator, b)
}

// Estimate uses the same selection exclusions and publication rules as Start.
func (s *EnrichService) Estimate(ctx context.Context, c EnrichCaller, in StartInput) (Estimate, error) {
	e := Estimate{Stages: []spec.Stage{}, Unpriced: []spec.Stage{}}
	b, err := s.selection(ctx, c, in)
	if err != nil {
		return e, err
	}
	e.Items, e.Skipped, err = s.repos.Enrich.SelectionCounts(ctx, c.GroupID, b)
	if err != nil {
		return e, err
	}
	settings, err := s.repos.Enrich.Settings(ctx, c.GroupID)
	if err != nil {
		return e, err
	}
	snap, err := s.rt.Resolve(ctx, ai.Scope{Group: c.GroupID, Actor: c.Initiator.UserID})
	if err != nil {
		return e, err
	}
	group, err := s.repos.Groups.GroupByID(ctx, c.GroupID)
	if err != nil {
		return e, err
	}
	for _, d := range enrich.Definitions() {
		if d.Stage == spec.StageCable && (!group.CablesEnabled || !c.Initiator.CableAccess) {
			continue
		}
		if d.Stage == spec.StageGarage && (!group.Garage.Enabled || s.garageStopped || !privateGarage(ctx, c)) {
			continue
		}
		if d.Stage == spec.StageValue && !enrich.ValueSourceAvailable(settings) {
			continue
		}
		if d.Run != nil || slices.Contains(settings.DisabledStages, string(d.Stage)) || d.Stage != spec.StageIdentify && len(in.Stages) > 0 && !slices.Contains(in.Stages, d.Stage) {
			continue
		}
		binding, err := snap.Lookup(ctx, d.Feature, in.Profiles[d.Stage])
		if err != nil {
			if d.Stage == spec.StageIdentify {
				e.Blocked = "no_model"
				break
			}
			continue
		}
		e.Stages = append(e.Stages, d.Stage)
		if !hasPrice(snap.Settings, binding, d.Stage) {
			e.Unpriced = append(e.Unpriced, d.Stage)
		}
	}
	day, month, err := s.repos.Enrich.PeriodSpend(ctx, c.GroupID)
	if err != nil {
		return e, err
	}
	e.limits(settings, day, month, snap.Settings.MonthlyMicros > 0)
	return e, nil
}

func hasPrice(settings ai.Settings, b ai.Binding, stage spec.Stage) bool {
	p := b.Profile()
	for _, conn := range settings.Connections {
		if conn.ID != p.Connection {
			continue
		}
		price, ok := conn.Prices[p.Model]
		if !ok {
			return false
		}
		if price.InputPerMillion == nil && price.OutputPerMillion == nil {
			return price.Request != nil
		}
		if price.InputPerMillion == nil || price.OutputPerMillion == nil {
			return false
		}
		return stage != spec.StageIdentify || !b.Allows("photos") || *price.InputPerMillion == 0 || price.ImageTokens != nil
	}
	return false
}

func (e *Estimate) limits(settings repo.EnrichSettings, day, month int64, aiCap bool) {
	e.PerItemMicros = settings.PerItemMicros
	e.Unlimited = true
	capAt := func(limit int64) {
		if e.Unlimited || limit < e.CeilingMicros {
			e.CeilingMicros = max(0, limit)
		}
		e.Unlimited = false
	}
	if n := int64(e.Items - e.Skipped); e.PerItemMicros > 0 && e.PerItemMicros <= math.MaxInt64/max(n, 1) {
		capAt(n * e.PerItemMicros)
	}
	if settings.PerBatchMicros > 0 {
		capAt(settings.PerBatchMicros)
	}
	if settings.DailyMicros > 0 {
		capAt(settings.DailyMicros - day)
	}
	if settings.MonthlyMicros > 0 {
		capAt(settings.MonthlyMicros - month)
	}
	if e.Blocked != "" {
		return
	}
	switch {
	case settings.DailyMicros > 0 && day >= settings.DailyMicros:
		e.Blocked = "ceiling:day"
	case settings.MonthlyMicros > 0 && month >= settings.MonthlyMicros:
		e.Blocked = "ceiling:month"
	case (!e.Unlimited || aiCap) && len(e.Unpriced) > 0:
		e.Blocked = "unpriced"
	}
}

// Pause fences running workers in the same transaction as the state change.
func (s *EnrichService) Pause(ctx context.Context, c EnrichCaller, id uuid.UUID) error {
	if err := s.member(ctx, c); err != nil {
		return err
	}
	return s.repos.Enrich.SetBatchState(ctx, c.GroupID, id, "paused", "user")
}

// Resume makes interrupted runs claimable.
func (s *EnrichService) Resume(ctx context.Context, c EnrichCaller, id uuid.UUID) error {
	if err := s.member(ctx, c); err != nil {
		return err
	}
	return s.repos.Enrich.SetBatchState(ctx, c.GroupID, id, "running", "")
}

// Cancel terminates unfinished runs and closes outstanding questions.
func (s *EnrichService) Cancel(ctx context.Context, c EnrichCaller, id uuid.UUID) error {
	if err := s.member(ctx, c); err != nil {
		return err
	}
	return s.repos.Enrich.Cancel(ctx, c.GroupID, id, "user")
}

// Settings returns secret names only.
func (s *EnrichService) Settings(ctx context.Context, c EnrichCaller) (repo.EnrichSettings, error) {
	if err := s.owner(ctx, c); err != nil {
		return repo.EnrichSettings{}, err
	}
	settings, err := s.repos.Enrich.Settings(ctx, c.GroupID)
	if s.barcode.TokenDiscogs != "" {
		settings.OperatorSecrets = append(settings.OperatorSecrets, "discogs")
	}
	if s.barcode.TokenBarcodespider != "" {
		settings.OperatorSecrets = append(settings.OperatorSecrets, "barcodespider")
	}
	return settings, err
}

func sourceCatalog() map[string][]string {
	names := map[string][]string{}
	for _, v := range sources.Catalog() {
		names[v.Name] = v.Credentials
	}
	return names
}

// SaveSettings validates source prices and derives credential availability on the server.
func (s *EnrichService) SaveSettings(ctx context.Context, c EnrichCaller, expected int, in repo.EnrichSettings) (int, error) {
	current, err := s.Settings(ctx, c)
	if err != nil {
		return 0, err
	}
	in.SecretsSet, in.OperatorSecrets = current.SecretsSet, current.OperatorSecrets
	if err := in.Validate(sourceCatalog()); err != nil {
		return 0, err
	}
	for _, src := range sources.Catalog() {
		if src.Pricing == sources.Unavailable && in.Sources[src.Name].Enabled {
			return 0, fmt.Errorf("%w: source %q is unavailable", repo.ErrEnrichInvalid, src.Name)
		}
		if _, err := src.Price(in.Sources[src.Name].Options); err != nil {
			return 0, fmt.Errorf("%w: %w", repo.ErrEnrichInvalid, err)
		}
	}
	return s.repos.Enrich.SaveSettings(ctx, c.GroupID, expected, in)
}

// SetSourceSecret stores a source token for this collection and source only,
// sealed when the instance has a sealing key.
func (s *EnrichService) SetSourceSecret(ctx context.Context, c EnrichCaller, name, value string) error {
	if err := s.owner(ctx, c); err != nil {
		return err
	}
	if !slices.Equal(sources.Credentials(name), []string{name}) || strings.TrimSpace(value) == "" {
		return repo.ErrEnrichInvalid
	}
	data, err := s.rt.Protect([]byte(c.GroupID.String()+"/"+name), []byte(value))
	if err != nil {
		return err
	}
	return s.repos.Enrich.SetSecret(ctx, c.GroupID, name, data)
}

// DeleteSourceSecret deletes only the collection's copy.
func (s *EnrichService) DeleteSourceSecret(ctx context.Context, c EnrichCaller, name string) error {
	if err := s.owner(ctx, c); err != nil {
		return err
	}
	if !slices.Equal(sources.Credentials(name), []string{name}) {
		return repo.ErrEnrichInvalid
	}
	return s.repos.Enrich.DeleteSecret(ctx, c.GroupID, name)
}

// ClearProductCache removes reusable research for the owner's collection.
func (s *EnrichService) ClearProductCache(ctx context.Context, c EnrichCaller) (int, error) {
	if err := s.owner(ctx, c); err != nil {
		return 0, err
	}
	return s.repos.Enrich.ClearProductCache(ctx, c.GroupID)
}

// SetSourceSecrets protects every credential before entering the write transaction.
func (s *EnrichService) SetSourceSecrets(ctx context.Context, c EnrichCaller, values map[string]string) error {
	if err := s.owner(ctx, c); err != nil {
		return err
	}
	if !credentialSet(slices.Sorted(maps.Keys(values))) {
		return repo.ErrEnrichInvalid
	}
	sealed := make(map[string][]byte, len(values))
	for name, value := range values {
		if strings.TrimSpace(value) == "" {
			return repo.ErrEnrichInvalid
		}
		data, err := s.rt.Protect([]byte(c.GroupID.String()+"/"+name), []byte(value))
		if err != nil {
			return err
		}
		sealed[name] = data
	}
	return s.repos.Enrich.SetSourceSecrets(ctx, c.GroupID, sealed)
}

func credentialSet(names []string) bool {
	if len(names) == 0 {
		return false
	}
	for _, src := range sources.Catalog() {
		slices.Sort(src.Credentials)
		if slices.Equal(names, src.Credentials) {
			return true
		}
	}
	return false
}

// DeleteSourceSecrets accepts only the complete set belonging to one source.
func (s *EnrichService) DeleteSourceSecrets(ctx context.Context, c EnrichCaller, names []string) error {
	if err := s.owner(ctx, c); err != nil {
		return err
	}
	names = slices.Clone(names)
	slices.Sort(names)
	if !credentialSet(names) {
		return repo.ErrEnrichInvalid
	}
	return s.repos.Enrich.DeleteSourceSecrets(ctx, c.GroupID, names)
}
