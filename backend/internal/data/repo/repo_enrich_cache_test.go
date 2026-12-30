package repo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichproductcache"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func seedFindings(t *testing.T, e testEnv) (string, EnrichClaim) {
	t.Helper()
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	key := strings.ReplaceAll(uuid.NewString(), "-", "")
	s, err := e.repos.Enrich.Settings(t.Context(), e.group.ID)
	require.NoError(t, err)
	body, err := json.Marshal(spec.ProductFindings{State: spec.StateSearchExhausted, Policy: s.ProductPolicy("documents")})
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, e.repos.Enrich.Apply(t.Context(), e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			return w.SaveProductCache(key, "documents", body)
		}))
	}
	return key, c
}

func TestProductCache_ScopedToGroup(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		key, c := seedFindings(t, e)
		r, ctx := e.repos.Enrich, t.Context()
		_, _, ok, err := r.ProductCache(ctx, uuid.New(), key, "documents")
		require.NoError(t, err)
		require.False(t, ok)
		n, err := r.ClearProductCache(ctx, uuid.New())
		require.NoError(t, err)
		require.Zero(t, n)
		_, _, ok, err = r.ProductCache(ctx, e.group.ID, key, "documents")
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error { return w.SaveProductCache(key, "documents", nil) }))
		_, _, ok, err = r.ProductCache(ctx, e.group.ID, key, "documents")
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestProductCache_IgnoredAfter180Days(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		key, _ := seedFindings(t, e)
		ctx := t.Context()
		q := e.client.EnrichProductCache
		require.NoError(t, q.Update().Where(enrichproductcache.IdentityKey(key)).SetUpdatedAt(time.Now().Add(-181*24*time.Hour)).Exec(ctx))
		_, _, ok, err := e.repos.Enrich.ProductCache(ctx, e.group.ID, key, "documents")
		require.NoError(t, err)
		require.False(t, ok)
		_, err = e.repos.Enrich.ReapRuns(ctx, time.Now())
		require.NoError(t, err)
		require.False(t, q.Query().Where(enrichproductcache.IdentityKey(key)).ExistX(ctx))
	})
}

func TestProductCache_NewlyTrustedSiteIsAMiss(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		key, _ := seedFindings(t, e)
		ctx, r := t.Context(), e.repos.Enrich
		s, err := r.Settings(ctx, e.group.ID)
		require.NoError(t, err)
		before := s
		s.TrustedDomains = []string{"example.com"}
		v, err := r.SaveSettings(ctx, e.group.ID, s.Version, s)
		require.NoError(t, err)
		defer func() { _, err := r.SaveSettings(ctx, e.group.ID, v, before); require.NoError(t, err) }()
		_, _, ok, err := r.ProductCache(ctx, e.group.ID, key, "documents")
		require.NoError(t, err)
		require.False(t, ok)
		n, err := r.ClearProductCache(ctx, e.group.ID)
		require.NoError(t, err)
		require.Positive(t, n)
	})
}

func TestProductPolicy(t *testing.T) {
	s := DefaultEnrichSettings()
	s.Sources = map[string]EnrichSourceConfig{"exa": {Enabled: true, Stages: []string{"documents"}}, "kagi": {Enabled: true, Stages: []string{"documents"}}}
	p := s.ProductPolicy("documents")
	for _, change := range []func(*EnrichSettings){
		func(s *EnrichSettings) { s.SearchBackend = "kagi" },
		func(s *EnrichSettings) { s.Conventions = "prefer English" },
		func(s *EnrichSettings) { s.MaxFileBytes++ },
		func(s *EnrichSettings) { s.MaxItemBytes++ },
		func(s *EnrichSettings) { s.Sources = nil },
		func(s *EnrichSettings) { s.ApprovedArchives = nil },
	} {
		copySettings := s
		change(&copySettings)
		require.NotEqual(t, p, copySettings.ProductPolicy("documents"))
	}
	s.ApprovedArchives[0], s.ApprovedArchives[1] = s.ApprovedArchives[1], s.ApprovedArchives[0]
	require.Equal(t, p, s.ProductPolicy("documents"))
}

func TestProductCache_NeverHoldsUnitFields(t *testing.T) {
	e := sqliteEnv()
	key, c := seedFindings(t, e)
	ctx, r := t.Context(), e.repos.Enrich
	s, err := r.Settings(ctx, e.group.ID)
	require.NoError(t, err)
	body := json.RawMessage(`{"state":"verified","policy":"` + s.ProductPolicy("documents") + `","title":"private","serialNumber":"private","files":[{"category":"manual","sha256":"` + strings.Repeat("a", 64) + `","url":"https://example.com/guide?private#private","filename":"private"}],"platforms":[{"platform":"linux","architecture":"any","status":"built_in","handle":"private","version":"private","url":"private"}]}`)
	require.NoError(t, r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error { return w.SaveProductCache(key, "documents", body) }))
	data, _, ok, err := r.ProductCache(ctx, e.group.ID, key, "documents")
	require.NoError(t, err)
	require.True(t, ok)
	require.NotContains(t, string(data), "private")
	require.Contains(t, string(data), "https://example.com/guide")
}

func TestProductCache_HostNoLongerTrustedIsAMiss(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, r := t.Context(), e.repos.Enrich
		s, err := r.Settings(ctx, e.group.ID)
		require.NoError(t, err)
		before := s
		s.TrustedDomains = []string{"files.example.org"}
		version, err := r.SaveSettings(ctx, e.group.ID, s.Version, s)
		require.NoError(t, err)
		key, _ := seedFindings(t, e)
		_, err = r.SaveSettings(ctx, e.group.ID, version, before)
		require.NoError(t, err)
		_, _, ok, err := r.ProductCache(ctx, e.group.ID, key, "documents")
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestProductCache_NotWrittenByDryRun(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, r := t.Context(), e.repos.Enrich
		in := selected(e.item(t, "camera").ID)
		in.DryRun = true
		startEnrich(t, e, in)
		c := mustClaim(t, e)
		s, err := r.Settings(ctx, e.group.ID)
		require.NoError(t, err)
		body, err := json.Marshal(spec.ProductFindings{State: spec.StateSearchExhausted, Policy: s.ProductPolicy("drivers")})
		require.NoError(t, err)
		key := strings.Repeat("e", 64)
		err = r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error { return w.SaveProductCache(key, "drivers", body) })
		require.ErrorContains(t, err, "dry run")
		_, _, ok, err := r.ProductCache(ctx, e.group.ID, key, "drivers")
		require.NoError(t, err)
		require.False(t, ok)
	})
}
