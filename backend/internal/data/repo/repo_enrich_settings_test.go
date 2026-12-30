package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsettings"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Stage names the tests use more than once.
var (
	stIdentify = string(spec.StageIdentify)
	stValue    = string(spec.StageValue)
)

const discogsSourceName = "discogs"

var enrichTestSources = map[string][]string{
	"exa": {"exa"}, "kagi": {"kagi"}, "nhtsa": nil, discogsSourceName: {discogsSourceName}, "barcodespider": {"barcodespider"},
}

// enrichPostgres returns a repository on a scratch PostgreSQL database built
// by the real migrations. It skips when TEST_POSTGRES_URL is unset.
func enrichPostgres(t *testing.T) *EnrichRepository {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_URL to a disposable PostgreSQL server with a CREATEDB role")
	}
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	name := "enrich_repo_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec("DROP DATABASE " + name)
		assert.NoError(t, err)
		_ = admin.Close()
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	fs, err := migrations.Migrations(config.DriverPostgres)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(config.DriverPostgres))
	require.NoError(t, goose.Up(db, config.DriverPostgres))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	return NewEnrichRepository(client)
}

// enrichDialects runs fn against SQLite and, when configured, PostgreSQL, each
// with a collection of its own.
func enrichDialects(t *testing.T, fn func(t *testing.T, r *EnrichRepository, gid uuid.UUID)) {
	t.Helper()
	t.Run("sqlite3", func(t *testing.T) {
		fn(t, tRepos.Enrich, enrichGroup(t, tRepos.Enrich))
	})
	t.Run("postgres", func(t *testing.T) {
		r := enrichPostgres(t)
		fn(t, r, enrichGroup(t, r))
	})
}

func enrichGroup(t *testing.T, r *EnrichRepository) uuid.UUID {
	t.Helper()
	g, err := r.db.Group.Create().SetName("enrichment " + uuid.NewString()).Save(context.Background())
	require.NoError(t, err)
	return g.ID
}

func TestEnrichSettings_DefaultsWhenMissing(t *testing.T) {
	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		got, err := r.Settings(context.Background(), gid)
		require.NoError(t, err)

		want := DefaultEnrichSettings()
		want.SecretsSet = []string{}
		assert.Equal(t, want, got)
		assert.Zero(t, got.Version, "no row has been written")

		assert.Equal(t, 2, got.Parallelism)
		assert.Equal(t, int64(500_000), got.PerItemMicros)
		assert.Equal(t, int64(10_000_000), got.PerBatchMicros)
		assert.Equal(t, int64(10_000_000), got.DailyMicros)
		assert.Equal(t, int64(100_000_000), got.MonthlyMicros)
		assert.Empty(t, got.DisabledStages)
		assert.Equal(t, "exa", got.SearchBackend)
		assert.Empty(t, got.Sources)
		assert.Equal(t, int64(200<<20), got.MaxFileBytes)
		assert.Equal(t, int64(2<<30), got.MaxItemBytes)
		assert.Equal(t, []string{"web.archive.org", "archive.org"}, got.ApprovedArchives)
		assert.Equal(t, 365, got.RevaluationDays)
		assert.Equal(t, 30, got.WarrantyLeadDays)

		// Reading never creates the row.
		n, err := r.db.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Count(context.Background())
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}

func TestEnrichSettings_DefaultsValidate(t *testing.T) {
	require.NoError(t, DefaultEnrichSettings().Validate(enrichTestSources))

	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		ctx := context.Background()
		version, err := r.SaveSettings(ctx, gid, 0, DefaultEnrichSettings())
		require.NoError(t, err)
		assert.Equal(t, 1, version)

		got, err := r.Settings(ctx, gid)
		require.NoError(t, err)
		want := DefaultEnrichSettings()
		want.Version = 1
		want.SecretsSet = []string{}
		assert.Equal(t, want, got)
		require.NoError(t, got.Validate(enrichTestSources))
	})
}

func TestEnrichSettings_SaveBumpsVersionAndChecksExpected(t *testing.T) {
	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		ctx := context.Background()
		s := DefaultEnrichSettings()
		s.Parallelism = 3
		s.PerItemMicros = 750_000
		s.Conventions = "Name things plainly."
		s.DisabledStages = []string{stValue}

		v1, err := r.SaveSettings(ctx, gid, 0, s)
		require.NoError(t, err)
		require.Equal(t, 1, v1)

		// A second writer that also read "no row" loses.
		_, err = r.SaveSettings(ctx, gid, 0, DefaultEnrichSettings())
		require.ErrorIs(t, err, ErrEnrichVersion)

		s.MonthlyMicros = 0
		v2, err := r.SaveSettings(ctx, gid, v1, s)
		require.NoError(t, err)
		require.Equal(t, 2, v2)

		// A stale and a made-up version are both refused and change nothing.
		for _, expected := range []int{v1, 7, -1} {
			stale := DefaultEnrichSettings()
			stale.Conventions = "stale"
			_, err = r.SaveSettings(ctx, gid, expected, stale)
			require.ErrorIs(t, err, ErrEnrichVersion, "expected version %d", expected)
		}

		got, err := r.Settings(ctx, gid)
		require.NoError(t, err)
		assert.Equal(t, 2, got.Version)
		assert.Equal(t, 3, got.Parallelism)
		assert.Equal(t, int64(750_000), got.PerItemMicros)
		assert.Zero(t, got.MonthlyMicros)
		assert.Equal(t, "Name things plainly.", got.Conventions)
		assert.Equal(t, []string{stValue}, got.DisabledStages)

		// Parallelism is also a column, so the run claim can read it under the row lock.
		row, err := r.db.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Only(ctx)
		require.NoError(t, err)
		assert.Equal(t, 3, row.Parallelism)
	})
}

func TestEnrichSettings_SaveRefusesInvalid(t *testing.T) {
	ctx := context.Background()
	gid := enrichGroup(t, tRepos.Enrich)
	s := DefaultEnrichSettings()
	s.Parallelism = 9
	_, err := tRepos.Enrich.SaveSettings(ctx, gid, 0, s)
	require.ErrorIs(t, err, ErrEnrichInvalid)
	got, err := tRepos.Enrich.Settings(ctx, gid)
	require.NoError(t, err)
	assert.Zero(t, got.Version)
}

func TestEnrichSettings_ScopedToCollection(t *testing.T) {
	ctx := context.Background()
	a, b := enrichGroup(t, tRepos.Enrich), enrichGroup(t, tRepos.Enrich)
	s := DefaultEnrichSettings()
	s.Conventions = "Only for A."
	v, err := tRepos.Enrich.SaveSettings(ctx, a, 0, s)
	require.NoError(t, err)
	require.NoError(t, tRepos.Enrich.SetSecret(ctx, a, "exa", []byte("sealed-a")))

	other, err := tRepos.Enrich.Settings(ctx, b)
	require.NoError(t, err)
	assert.Zero(t, other.Version)
	assert.Empty(t, other.Conventions)
	assert.Empty(t, other.SecretsSet)

	// A's version does not let anyone write B.
	_, err = tRepos.Enrich.SaveSettings(ctx, b, v, s)
	require.ErrorIs(t, err, ErrEnrichVersion)
	_, ok, err := tRepos.Enrich.Secret(ctx, b, "exa")
	require.NoError(t, err)
	assert.False(t, ok)

	// A collection that does not exist cannot get a row.
	_, err = tRepos.Enrich.SaveSettings(ctx, uuid.New(), 0, s)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrEnrichVersion)
}

func TestEnrichSettings_ValidateRejects(t *testing.T) {
	long := strings.Repeat("é", 8001)
	manyFields := make([]string, 101)
	for i := range manyFields {
		manyFields[i] = "field " + strings.Repeat("x", i%7+1)
	}
	cases := []struct {
		name string
		edit func(*EnrichSettings)
	}{
		{"parallelism 0", func(s *EnrichSettings) { s.Parallelism = 0 }},
		{"parallelism 9", func(s *EnrichSettings) { s.Parallelism = 9 }},
		{"Garage cannot decode VINs", func(s *EnrichSettings) {
			s.Sources = map[string]EnrichSourceConfig{"nhtsa": {Enabled: true, Stages: []string{"garage"}}}
		}},
		{"identify disabled", func(s *EnrichSettings) { s.DisabledStages = []string{stIdentify} }},
		{"verify disabled", func(s *EnrichSettings) { s.DisabledStages = []string{"record", "verify"} }},
		{"unknown stage disabled", func(s *EnrichSettings) { s.DisabledStages = []string{"polish"} }},
		{"unknown source", func(s *EnrichSettings) { s.Sources = map[string]EnrichSourceConfig{"bing": {}} }},
		{"unknown stage on a source", func(s *EnrichSettings) {
			s.Sources = map[string]EnrichSourceConfig{"nhtsa": {Enabled: true, Stages: []string{"polish"}}}
		}},
		{"conventions too long", func(s *EnrichSettings) { s.Conventions = long }},
		{"too many retired fields", func(s *EnrichSettings) { s.RetiredFields = manyFields }},
		{"empty retired field", func(s *EnrichSettings) { s.RetiredFields = []string{" "} }},
		{"exa enabled with no secret", func(s *EnrichSettings) {
			s.Sources = map[string]EnrichSourceConfig{"exa": {Enabled: true, Stages: []string{stIdentify}}}
		}},
		{"unknown search backend", func(s *EnrichSettings) { s.SearchBackend = "bing" }},
		{"negative per item", func(s *EnrichSettings) { s.PerItemMicros = -1 }},
		{"negative per batch", func(s *EnrichSettings) { s.PerBatchMicros = -1 }},
		{"negative daily", func(s *EnrichSettings) { s.DailyMicros = -1 }},
		{"negative monthly", func(s *EnrichSettings) { s.MonthlyMicros = -1 }},
		{"negative file size", func(s *EnrichSettings) { s.MaxFileBytes = -1 }},
		{"negative item size", func(s *EnrichSettings) { s.MaxItemBytes = -1 }},
		{"no file size limit", func(s *EnrichSettings) { s.MaxFileBytes = 0 }},
		{"no item size limit", func(s *EnrichSettings) { s.MaxItemBytes = 0 }},
		{"file size above the ceiling", func(s *EnrichSettings) { s.MaxFileBytes = EnrichFileCeiling + 1 }},
		{"item size above the ceiling", func(s *EnrichSettings) { s.MaxItemBytes = EnrichItemCeiling + 1 }},
		{"negative revaluation", func(s *EnrichSettings) { s.RevaluationDays = -1 }},
		{"negative warranty lead", func(s *EnrichSettings) { s.WarrantyLeadDays = -1 }},
		{"archive with a scheme", func(s *EnrichSettings) { s.ApprovedArchives = []string{"https://archive.org"} }},
		{"per item above per batch", func(s *EnrichSettings) { s.PerItemMicros = s.PerBatchMicros + 1 }},
		{"per batch above daily", func(s *EnrichSettings) { s.PerBatchMicros = s.DailyMicros + 1 }},
		{"daily above monthly", func(s *EnrichSettings) { s.DailyMicros = s.MonthlyMicros + 1 }},
		{"per item above monthly with the middle two unset", func(s *EnrichSettings) {
			s.PerBatchMicros, s.DailyMicros = 0, 0
			s.PerItemMicros = s.MonthlyMicros + 1
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultEnrichSettings()
			tc.edit(&s)
			err := s.Validate(enrichTestSources)
			require.ErrorIs(t, err, ErrEnrichInvalid)
		})
	}
}

func TestEnrichSettings_ValidateAccepts(t *testing.T) {
	cases := []struct {
		name string
		edit func(*EnrichSettings)
	}{
		{"no ceilings at all", func(s *EnrichSettings) {
			s.PerItemMicros, s.PerBatchMicros, s.DailyMicros, s.MonthlyMicros = 0, 0, 0, 0
		}},
		{"only a per item ceiling", func(s *EnrichSettings) {
			s.PerItemMicros, s.PerBatchMicros, s.DailyMicros, s.MonthlyMicros = 9_000_000_000, 0, 0, 0
		}},
		{"all four equal", func(s *EnrichSettings) {
			s.PerItemMicros, s.PerBatchMicros, s.DailyMicros, s.MonthlyMicros = 5, 5, 5, 5
		}},
		{"a gap in the middle", func(s *EnrichSettings) {
			s.PerItemMicros, s.PerBatchMicros, s.DailyMicros, s.MonthlyMicros = 5, 0, 0, 6
		}},
		{"parallelism 1 and 8", func(s *EnrichSettings) { s.Parallelism = 8 }},
		{"every stage that may be disabled", func(s *EnrichSettings) {
			s.DisabledStages = []string{"record", "documents", "drivers", "purchase", "warranty", stValue, "cable", "garage"}
		}},
		{"conventions at the limit", func(s *EnrichSettings) { s.Conventions = strings.Repeat("é", 8000) }},
		{"a keyless source enabled", func(s *EnrichSettings) {
			s.Sources = map[string]EnrichSourceConfig{"nhtsa": {Enabled: true, Stages: []string{stIdentify}}}
		}},
		{"a keyed source listed but off", func(s *EnrichSettings) {
			s.Sources = map[string]EnrichSourceConfig{"exa": {Stages: []string{stIdentify}}}
		}},
		{"a keyed source with its secret", func(s *EnrichSettings) {
			s.SecretsSet = []string{"exa"}
			s.Sources = map[string]EnrichSourceConfig{"exa": {Enabled: true}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultEnrichSettings()
			tc.edit(&s)
			require.NoError(t, s.Validate(enrichTestSources))
		})
	}
}

// Discogs and Barcode Spider may run on the operator's token when the
// collection has no secret of its own.
func TestEnrichSettings_ValidateOperatorTokens(t *testing.T) {
	for _, source := range []string{discogsSourceName, "barcodespider"} {
		t.Run(source, func(t *testing.T) {
			s := DefaultEnrichSettings()
			s.Sources = map[string]EnrichSourceConfig{source: {Enabled: true, Stages: []string{stIdentify}}}
			require.ErrorIs(t, s.Validate(enrichTestSources), ErrEnrichInvalid, "neither is set")

			operator := s
			operator.OperatorSecrets = []string{source}
			require.NoError(t, operator.Validate(enrichTestSources), "operator token only")

			collection := s
			collection.SecretsSet = []string{source}
			require.NoError(t, collection.Validate(enrichTestSources), "collection secret only")

			both := s
			both.SecretsSet, both.OperatorSecrets = []string{source}, []string{source}
			require.NoError(t, both.Validate(enrichTestSources), "both")

			// Another source's token does not help.
			wrong := s
			wrong.OperatorSecrets = []string{"exa"}
			require.ErrorIs(t, wrong.Validate(enrichTestSources), ErrEnrichInvalid)
		})
	}
}

func TestEnrichSecret_NeverReturnedInSettings(t *testing.T) {
	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		ctx := context.Background()
		sealed := []byte("sealed-bytes-\x00\xff-fixture")
		require.NoError(t, r.SetSecret(ctx, gid, "kagi", []byte("other-sealed")))
		require.NoError(t, r.SetSecret(ctx, gid, "exa", sealed))

		s := DefaultEnrichSettings()
		// What a client sends for the read-only fields is never stored.
		s.SecretsSet = []string{discogsSourceName}
		s.OperatorSecrets = []string{"barcodespider"}
		_, err := r.SaveSettings(ctx, gid, 0, s)
		require.NoError(t, err)

		got, err := r.Settings(ctx, gid)
		require.NoError(t, err)
		assert.Equal(t, []string{"exa", "kagi"}, got.SecretsSet)
		assert.Empty(t, got.OperatorSecrets)

		out, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(out), "sealed")
		assert.NotContains(t, string(out), "operatorSecrets")

		row, err := r.db.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Only(ctx)
		require.NoError(t, err)
		assert.NotContains(t, row.Body, "sealed")
		assert.NotContains(t, row.Body, "secretsSet")
		assert.NotContains(t, row.Body, discogsSourceName)
		assert.NotContains(t, row.Body, "barcodespider")

		// The stored row does not print its bytes either.
		secret, err := r.db.EnrichSecret.Query().First(ctx)
		require.NoError(t, err)
		assert.NotContains(t, secret.String(), "sealed-bytes")
	})
}

func TestEnrichSecret_RoundTripAndReplace(t *testing.T) {
	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		ctx := context.Background()
		_, ok, err := r.Secret(ctx, gid, "exa")
		require.NoError(t, err)
		require.False(t, ok)

		first := []byte{0x00, 0x01, 0xfe, 0xff}
		require.NoError(t, r.SetSecret(ctx, gid, "exa", first))
		got, ok, err := r.Secret(ctx, gid, "exa")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, first, got)

		second := []byte("replacement")
		require.NoError(t, r.SetSecret(ctx, gid, "exa", second))
		got, ok, err = r.Secret(ctx, gid, "exa")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, second, got)

		rows, err := r.db.EnrichSecret.Query().All(ctx)
		require.NoError(t, err)
		mine := 0
		for _, row := range rows {
			if row.GroupID == gid {
				mine++
				assert.Equal(t, 2, row.Version)
			}
		}
		assert.Equal(t, 1, mine)
	})
}

func TestEnrichSecret_RejectsBadInput(t *testing.T) {
	ctx := context.Background()
	gid := enrichGroup(t, tRepos.Enrich)
	for _, name := range []string{"", "Exa", "exa key", "../exa", strings.Repeat("a", 65)} {
		require.ErrorIs(t, tRepos.Enrich.SetSecret(ctx, gid, name, []byte("x")), ErrEnrichInvalid, "name %q", name)
	}
	require.ErrorIs(t, tRepos.Enrich.SetSecret(ctx, gid, "exa", nil), ErrEnrichInvalid)
	require.NoError(t, tRepos.Enrich.SetSecret(ctx, gid, "ebay_client_id", []byte("x")))
}

func TestEnrichSettings_TrustedDomains(t *testing.T) {
	s := DefaultEnrichSettings()
	require.Equal(t, []string{}, s.TrustedDomains)
	s.TrustedDomains = nil
	require.NotNil(t, s.normalized().TrustedDomains)
	s.TrustedDomains = []string{"files.example.org"}
	require.NoError(t, s.check())
	s.TrustedDomains = []string{"https://files.example.org"}
	require.Error(t, s.check())
	s.TrustedDomains = strings.Split(strings.Repeat("example.org,", enrichMaxArchives)+"example.org", ",")
	require.Error(t, s.check())
}

// A document saved while zero still meant "no limit" must read back bounded.
func TestEnrichSettings_OldUnlimitedSizesAreBounded(t *testing.T) {
	s := DefaultEnrichSettings()
	s.MaxFileBytes, s.MaxItemBytes = 0, EnrichItemCeiling+1
	got := s.normalized()
	assert.Equal(t, DefaultEnrichSettings().MaxFileBytes, got.MaxFileBytes)
	assert.Equal(t, DefaultEnrichSettings().MaxItemBytes, got.MaxItemBytes)
}

func TestSourceSecretSet(t *testing.T) {
	enrichDialects(t, func(t *testing.T, r *EnrichRepository, gid uuid.UUID) {
		ctx := t.Context()
		names := []string{"ebay_client_id", "ebay_client_secret"}
		values := map[string][]byte{names[0]: []byte("one"), names[1]: []byte("two")}
		require.NoError(t, r.SetSourceSecrets(ctx, gid, values))
		got, gen, err := r.SourceSecretSet(ctx, gid, names)
		require.NoError(t, err)
		require.Equal(t, values, got)
		require.NotEmpty(t, gen)
		require.Error(t, r.SetSourceSecrets(ctx, gid, map[string][]byte{names[0]: []byte("other"), names[1]: nil}))
		got, again, err := r.SourceSecretSet(ctx, gid, []string{names[1], names[0]})
		require.NoError(t, err)
		require.Equal(t, values, got)
		require.Equal(t, gen, again)
		require.NoError(t, r.SetSourceSecrets(ctx, gid, values))
		_, rotated, err := r.SourceSecretSet(ctx, gid, names)
		require.NoError(t, err)
		require.NotEqual(t, gen, rotated)
		require.NoError(t, r.DeleteSourceSecrets(ctx, gid, names))
		require.NoError(t, r.SetSourceSecrets(ctx, gid, values))
		_, recreated, err := r.SourceSecretSet(ctx, gid, names)
		require.NoError(t, err)
		require.NotEqual(t, gen, recreated)
	})
}

func TestListingSettings(t *testing.T) {
	s := DefaultEnrichSettings()
	keys := map[string][]string{"ebay": {"ebay_client_id", "ebay_client_secret"}, "discogs_market": {discogsSourceName}}
	s.Sources = map[string]EnrichSourceConfig{"ebay": {Enabled: true, Stages: []string{stValue}, Options: map[string]string{"marketplace": "EBAY_US"}}}
	s.SecretsSet = []string{"ebay_client_id"}
	require.ErrorIs(t, s.Validate(keys), ErrEnrichInvalid)
	s.SecretsSet = keys["ebay"]
	require.NoError(t, s.Validate(keys))
	s.Sources["ebay"].Options["marketplace"] = "https://other.example"
	require.ErrorIs(t, s.Validate(keys), ErrEnrichInvalid)
	s.Sources = map[string]EnrichSourceConfig{"discogs_market": {Enabled: true, Stages: []string{stValue}}}
	s.OperatorSecrets = []string{discogsSourceName}
	require.NoError(t, s.Validate(keys))
}
