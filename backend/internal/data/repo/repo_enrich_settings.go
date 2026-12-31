package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsecret"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsettings"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// Limits on the enrichment settings document.
const (
	EnrichMinParallelism    = 1
	EnrichMaxParallelism    = 8
	EnrichMaxConventions    = 8000 // characters
	EnrichMaxRetiredFields  = 100
	enrichMaxRetiredField   = 255
	enrichMaxArchives       = 50
	enrichMaxSourceOptions  = 16
	enrichMaxSourceOption   = 255
	enrichDefaultSearch     = "exa"
	enrichAlternativeSearch = "kagi"
)

var (
	// ErrEnrichVersion reports that the settings were saved by someone else
	// after the caller read them.
	ErrEnrichVersion = errors.New("enrichment settings changed since they were read")
	// ErrEnrichInvalid wraps every validation failure. The wrapped text says
	// which rule failed and never contains a secret.
	ErrEnrichInvalid = errors.New("invalid enrichment settings")

	enrichSecretName  = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	enrichArchiveHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
)

// EnrichSourceConfig is one research source as a collection configured it.
type EnrichSourceConfig struct {
	Enabled bool              `json:"enabled"`
	Stages  []string          `json:"stages"`
	Options map[string]string `json:"options,omitempty"`
}

// EnrichSettings is one collection's enrichment configuration. Money is in
// micro-USD, the unit AI usage is priced in; a ceiling of 0 means none.
type EnrichSettings struct {
	// Version is the token a save must send back. 0 means never saved.
	Version     int `json:"version"`
	Parallelism int `json:"parallelism"` // 1–8

	PerItemMicros  int64 `json:"perItemMicros"`
	PerBatchMicros int64 `json:"perBatchMicros"`
	// DailyMicros and MonthlyMicros cap the collection's enrichment spend
	// across models and paid sources.
	DailyMicros   int64 `json:"dailyMicros"`
	MonthlyMicros int64 `json:"monthlyMicros"`

	DisabledStages   []string                      `json:"disabledStages"`
	Conventions      string                        `json:"conventions"`   // at most 8,000 characters
	RetiredFields    []string                      `json:"retiredFields"` // at most 100
	SearchBackend    string                        `json:"searchBackend"` // "exa" | "kagi"
	Sources          map[string]EnrichSourceConfig `json:"sources"`
	MaxFileBytes     int64                         `json:"maxFileBytes"`
	MaxItemBytes     int64                         `json:"maxItemBytes"`
	TrustedDomains   []string                      `json:"trustedDomains"`
	ApprovedArchives []string                      `json:"approvedArchives"`
	RevaluationDays  int                           `json:"revaluationDays"`
	WarrantyLeadDays int                           `json:"warrantyLeadDays"`

	// SecretsSet is read-only: the names that have a stored secret. The
	// values are never part of the settings.
	SecretsSet []string `json:"secretsSet"`
	// OperatorSecrets names the sources the operator's configuration supplies
	// a token for. The caller fills it before Validate; it is never stored
	// and never returned.
	OperatorSecrets []string `json:"-"`
}

// DefaultEnrichSettings is what a collection has before an owner saves anything.
func DefaultEnrichSettings() EnrichSettings {
	return EnrichSettings{
		Parallelism:      2,
		PerItemMicros:    500_000,     // $0.50
		PerBatchMicros:   10_000_000,  // $10
		DailyMicros:      10_000_000,  // $10
		MonthlyMicros:    100_000_000, // $100
		DisabledStages:   []string{},
		RetiredFields:    []string{},
		SearchBackend:    enrichDefaultSearch,
		Sources:          map[string]EnrichSourceConfig{},
		MaxFileBytes:     200 << 20, // 200 MiB
		MaxItemBytes:     2 << 30,   // 2 GiB
		TrustedDomains:   []string{},
		ApprovedArchives: []string{"web.archive.org", "archive.org"},
		RevaluationDays:  365,
		WarrantyLeadDays: 30,
	}
}

func enrichInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrEnrichInvalid, fmt.Sprintf(format, args...))
}

func enrichStageKnown(name string) bool {
	return slices.Contains(spec.Stages(), spec.Stage(name))
}

// Validate requires the complete credential set for every enabled source.
func (s EnrichSettings) Validate(knownSources map[string][]string) error {
	if err := s.check(); err != nil {
		return err
	}
	for name, source := range s.Sources {
		names, known := knownSources[name]
		if !known {
			return enrichInvalid("unknown source %q", name)
		}
		if (name == "pricecharting" || name == "discogs_market") && len(source.Options) > 0 {
			return enrichInvalid("invalid options on source %q", name)
		}
		if name == "ebay" {
			for key, v := range source.Options {
				if key != "marketplace" || !slices.Contains([]string{"EBAY_US", "EBAY_GB", "EBAY_CA", "EBAY_AU", "EBAY_DE", "EBAY_FR", "EBAY_IT", "EBAY_ES"}, v) {
					return enrichInvalid("invalid marketplace on source %q", name)
				}
			}
		}
		if !source.Enabled {
			continue
		}
		for _, key := range names {
			if !slices.Contains(s.SecretsSet, key) && !slices.Contains(s.OperatorSecrets, key) {
				return enrichInvalid("source %q is enabled without its key", name)
			}
		}
	}
	return nil
}

// check holds every rule that does not depend on the source catalog, so the
// repository can refuse a malformed document whoever the caller is.
func (s EnrichSettings) check() error {
	if s.Parallelism < EnrichMinParallelism || s.Parallelism > EnrichMaxParallelism {
		return enrichInvalid("parallelism must be between %d and %d", EnrichMinParallelism, EnrichMaxParallelism)
	}
	if err := s.checkCeilings(); err != nil {
		return err
	}
	for _, stage := range s.DisabledStages {
		switch {
		case !enrichStageKnown(stage):
			return enrichInvalid("unknown stage %q", stage)
		case stage == string(spec.StageIdentify), stage == string(spec.StageVerify):
			return enrichInvalid("stage %q cannot be disabled", stage)
		}
	}
	if utf8.RuneCountInString(s.Conventions) > EnrichMaxConventions {
		return enrichInvalid("conventions are limited to %d characters", EnrichMaxConventions)
	}
	if len(s.RetiredFields) > EnrichMaxRetiredFields {
		return enrichInvalid("at most %d retired fields", EnrichMaxRetiredFields)
	}
	for _, field := range s.RetiredFields {
		if strings.TrimSpace(field) == "" || utf8.RuneCountInString(field) > enrichMaxRetiredField {
			return enrichInvalid("a retired field name must have 1 to %d characters", enrichMaxRetiredField)
		}
	}
	if s.SearchBackend != enrichDefaultSearch && s.SearchBackend != enrichAlternativeSearch && (sources.FixtureSearch() == nil || sources.FixtureSearch().Name() != s.SearchBackend) {
		return enrichInvalid("search backend must be %q or %q", enrichDefaultSearch, enrichAlternativeSearch)
	}
	for name, source := range s.Sources {
		for _, stage := range source.Stages {
			if !sources.AllowedStage(name, stage) {
				return enrichInvalid("unknown stage %q on source %q", stage, name)
			}
		}
		if len(source.Options) > enrichMaxSourceOptions {
			return enrichInvalid("source %q has too many options", name)
		}
		for key, value := range source.Options {
			if key == "" || len(key) > enrichMaxSourceOption || len(value) > enrichMaxSourceOption {
				return enrichInvalid("an option of source %q is empty or too long", name)
			}
		}
	}
	if !sizeAllowed(s.MaxFileBytes, EnrichFileCeiling) || !sizeAllowed(s.MaxItemBytes, EnrichItemCeiling) {
		return enrichInvalid("size limits must be between 1 byte and %d bytes per file, %d per item", EnrichFileCeiling, EnrichItemCeiling)
	}
	if err := checkDownloadHosts(s.ApprovedArchives, "approved archive"); err != nil {
		return err
	}
	if err := checkDownloadHosts(s.TrustedDomains, "trusted domain"); err != nil {
		return err
	}
	if s.RevaluationDays < 0 || s.WarrantyLeadDays < 0 {
		return enrichInvalid("day counts cannot be negative")
	}
	return nil
}

func checkDownloadHosts(hosts []string, kind string) error {
	if len(hosts) > enrichMaxArchives {
		return enrichInvalid("at most %d %ss", enrichMaxArchives, kind)
	}
	for _, host := range hosts {
		if !enrichArchiveHost.MatchString(host) {
			return enrichInvalid("%s must be a lower-case host name", kind)
		}
	}
	return nil
}

// checkCeilings requires per item ≤ per batch ≤ daily ≤ monthly among the
// ceilings that are set. A ceiling of 0 is not set and takes no part.
func (s EnrichSettings) checkCeilings() error {
	ceilings := []struct {
		name   string
		micros int64
	}{
		{"per item", s.PerItemMicros},
		{"per batch", s.PerBatchMicros},
		{"daily", s.DailyMicros},
		{"monthly", s.MonthlyMicros},
	}
	smaller := -1
	for i, c := range ceilings {
		if c.micros < 0 {
			return enrichInvalid("the %s ceiling cannot be negative", c.name)
		}
		if c.micros == 0 {
			continue
		}
		if smaller >= 0 && ceilings[smaller].micros > c.micros {
			return enrichInvalid("the %s ceiling cannot be above the %s ceiling", ceilings[smaller].name, c.name)
		}
		smaller = i
	}
	return nil
}

// stored returns the document as it is written: without the fields that live
// in columns or are derived on read.
func (s EnrichSettings) stored() EnrichSettings {
	s.Version = 0
	s.SecretsSet = nil
	s.OperatorSecrets = nil
	return s.normalized()
}

// The most one downloaded file, and all files archived for one item, may
// take. They bound what a collection's own settings can allow, so a
// collection cannot fill storage that others share.
const (
	EnrichFileCeiling int64 = 1 << 30
	EnrichItemCeiling int64 = 8 << 30
)

func sizeAllowed(n, ceiling int64) bool { return n >= 1 && n <= ceiling }

// normalized replaces nil collections so a client always reads arrays and an
// object, never null.
func (s EnrichSettings) normalized() EnrichSettings {
	// A document saved before the ceilings existed may hold zero, which once
	// meant no limit. No collection may switch the limits off.
	if !sizeAllowed(s.MaxFileBytes, EnrichFileCeiling) {
		s.MaxFileBytes = min(DefaultEnrichSettings().MaxFileBytes, EnrichFileCeiling)
	}
	if !sizeAllowed(s.MaxItemBytes, EnrichItemCeiling) {
		s.MaxItemBytes = min(DefaultEnrichSettings().MaxItemBytes, EnrichItemCeiling)
	}
	if s.DisabledStages == nil {
		s.DisabledStages = []string{}
	}
	if s.RetiredFields == nil {
		s.RetiredFields = []string{}
	}
	if s.TrustedDomains == nil {
		s.TrustedDomains = []string{}
	}
	if s.ApprovedArchives == nil {
		s.ApprovedArchives = []string{}
	}
	if s.Sources == nil {
		s.Sources = map[string]EnrichSourceConfig{}
	}
	for name, source := range s.Sources {
		if source.Stages == nil {
			source.Stages = []string{}
			s.Sources[name] = source
		}
	}
	return s
}

// enrichStoredBody is the JSON shape of the body column. The read-only and
// column-backed fields are left out so the document cannot disagree with them.
type enrichStoredBody struct {
	EnrichSettings
	Version     *struct{} `json:"version,omitempty"`
	Parallelism *struct{} `json:"parallelism,omitempty"`
	SecretsSet  *struct{} `json:"secretsSet,omitempty"`
}

// Settings returns the collection's settings, or the defaults with version 0
// when none were saved. It never creates a row.
func (r *EnrichRepository) Settings(ctx context.Context, gid uuid.UUID) (EnrichSettings, error) {
	s := DefaultEnrichSettings()
	row, err := r.db.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
	case err != nil:
		return EnrichSettings{}, err
	default:
		if err := json.Unmarshal([]byte(row.Body), &s); err != nil {
			return EnrichSettings{}, fmt.Errorf("stored enrichment settings: %w", err)
		}
		// Drop obsolete stage permissions on read. Never translate a VIN grant into recall access.
		for name, cfg := range s.Sources {
			cfg.Stages = slices.DeleteFunc(cfg.Stages, func(stage string) bool { return !sources.AllowedStage(name, stage) })
			s.Sources[name] = cfg
		}
		s.Version = row.Version
		s.Parallelism = row.Parallelism
	}
	names, err := r.db.EnrichSecret.Query().
		Where(enrichsecret.GroupID(gid)).
		Order(ent.Asc(enrichsecret.FieldName)).
		Select(enrichsecret.FieldName).
		Strings(ctx)
	if err != nil {
		return EnrichSettings{}, err
	}
	s.SecretsSet = append([]string{}, names...)
	s.OperatorSecrets = nil
	return s.normalized(), nil
}

// SaveSettings writes the settings when expected is still the stored version
// (0 for a collection that has none) and returns the new version. A caller
// that read an older version gets ErrEnrichVersion and nothing is written.
// Callers run Validate first; SaveSettings itself refuses a malformed document.
func (r *EnrichRepository) SaveSettings(ctx context.Context, gid uuid.UUID, expected int, s EnrichSettings) (int, error) {
	if err := s.check(); err != nil {
		return 0, err
	}
	body, err := json.Marshal(enrichStoredBody{EnrichSettings: s.stored()})
	if err != nil {
		return 0, err
	}
	if expected < 0 {
		return 0, ErrEnrichVersion
	}
	if expected == 0 {
		row, err := r.db.EnrichSettings.Create().
			SetGroupID(gid).
			SetBody(string(body)).
			SetParallelism(s.Parallelism).
			Save(ctx)
		if err == nil {
			return row.Version, nil
		}
		if !ent.IsConstraintError(err) {
			return 0, err
		}
		// The unique index refused a second row, or the collection is gone.
		exists, lookupErr := r.db.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Exist(ctx)
		if lookupErr == nil && exists {
			return 0, ErrEnrichVersion
		}
		return 0, err
	}
	// The version predicate makes this a compare-and-swap in one statement.
	n, err := r.db.EnrichSettings.Update().
		Where(enrichsettings.GroupID(gid), enrichsettings.Version(expected)).
		SetVersion(expected + 1).
		SetBody(string(body)).
		SetParallelism(s.Parallelism).
		Save(ctx)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, ErrEnrichVersion
	}
	return expected + 1, nil
}

// SetSecret stores a source key that the caller has already sealed, replacing
// any earlier one of that name. The repository never sees the plain value.
func (r *EnrichRepository) SetSecret(ctx context.Context, gid uuid.UUID, name string, sealed []byte) error {
	if !enrichSecretName.MatchString(name) {
		return enrichInvalid("a secret name has 1 to 64 lower-case letters, digits or underscores")
	}
	if len(sealed) == 0 {
		return enrichInvalid("a secret cannot be empty")
	}
	replace := func() (int, error) {
		return r.db.EnrichSecret.Update().
			Where(enrichsecret.GroupID(gid), enrichsecret.Name(name)).
			SetSealed(sealed).
			AddVersion(1).
			Save(ctx)
	}
	n, err := replace()
	if err != nil || n > 0 {
		return err
	}
	err = r.db.EnrichSecret.Create().SetGroupID(gid).SetName(name).SetSealed(sealed).Exec(ctx)
	if !ent.IsConstraintError(err) {
		return err
	}
	// Someone stored the same name between the two statements: replace theirs.
	n, replaceErr := replace()
	if replaceErr != nil {
		return replaceErr
	}
	if n == 0 {
		return err
	}
	return nil
}

// Secret returns the sealed bytes stored under name, and whether there are any.
func (r *EnrichRepository) Secret(ctx context.Context, gid uuid.UUID, name string) ([]byte, bool, error) {
	row, err := r.db.EnrichSecret.Query().
		Where(enrichsecret.GroupID(gid), enrichsecret.Name(name)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return row.Sealed, true, nil
}

// SetSourceSecrets replaces all sealed values or rolls back the whole set.
func (r *EnrichRepository) SetSourceSecrets(ctx context.Context, gid uuid.UUID, values map[string][]byte) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		store := NewEnrichRepository(tx.Client())
		for _, name := range slices.Sorted(maps.Keys(values)) {
			if err := store.SetSecret(ctx, gid, name, values[name]); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteSourceSecrets removes a set atomically in one statement.
func (r *EnrichRepository) DeleteSourceSecrets(ctx context.Context, gid uuid.UUID, names []string) error {
	_, err := r.db.EnrichSecret.Delete().Where(enrichsecret.GroupID(gid), enrichsecret.NameIn(names...)).Exec(ctx)
	return err
}

// SourceSecretSet reads sealed values and their generation in the same snapshot.
func (r *EnrichRepository) SourceSecretSet(ctx context.Context, gid uuid.UUID, names []string) (map[string][]byte, string, error) {
	rows, err := r.db.EnrichSecret.Query().Where(enrichsecret.GroupID(gid), enrichsecret.NameIn(names...)).Order(ent.Asc(enrichsecret.FieldName)).All(ctx)
	if err != nil {
		return nil, "", err
	}
	values := make(map[string][]byte, len(rows))
	var generation strings.Builder
	for _, row := range rows {
		values[row.Name] = row.Sealed
		fmt.Fprintf(&generation, "%s:%s:%d/", row.Name, row.ID, row.Version)
	}
	return values, generation.String(), nil
}
