package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const enrichSettingsPath = "/api/v1/enrichment/settings"

func decodeEnrichSettings(t *testing.T, res *httptest.ResponseRecorder) repo.EnrichSettings {
	t.Helper()
	var out repo.EnrichSettings
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out), res.Body.String())
	return out
}

func TestEnrichSettings_OwnerOnly(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, member := o.member("enrich-member@example.test")
	key, err := o.a.services.User.CreateAPIKey(t.Context(), o.uid, repo.APIKeyCreate{Name: "Enrichment settings denial"})
	require.NoError(t, err)

	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodGet, enrichSettingsPath, "", "", nil).Code)
	body := repo.DefaultEnrichSettings()
	body.PerItemMicros = 1
	// A member may not read or write, and neither may a static key, even the owner's.
	for name, token := range map[string]string{"member": member, "api key": key.Token} {
		require.Equal(t, http.StatusForbidden, f.request(http.MethodGet, enrichSettingsPath, token, o.gid.String(), nil).Code, name)
		require.Equal(t, http.StatusForbidden, f.request(http.MethodPut, enrichSettingsPath, token, o.gid.String(), body).Code, name)
	}
	got, err := o.a.repos.Enrich.Settings(t.Context(), o.gid)
	require.NoError(t, err)
	assert.Zero(t, got.Version, "a refused write stored nothing")

	// A cross-origin write is refused even with the owner's session.
	req := httptest.NewRequest(http.MethodPut, enrichSettingsPath, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("X-Tenant", o.gid.String())
	req.Header.Set("Origin", "https://unrelated.invalid")
	req.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	o.r.ServeHTTP(denied, req)
	require.Equal(t, http.StatusForbidden, denied.Code)
}

func TestEnrichSettings_ReadDefaultsThenSave(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}

	res := f.request(http.MethodGet, enrichSettingsPath, o.token, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	got := decodeEnrichSettings(t, res)
	assert.Zero(t, got.Version)
	assert.Equal(t, int64(500_000), got.PerItemMicros)
	assert.Equal(t, int64(10_000_000), got.PerBatchMicros)
	assert.Equal(t, int64(10_000_000), got.DailyMicros)
	assert.Equal(t, int64(100_000_000), got.MonthlyMicros)
	// Arrays and the sources object are never null for a client.
	for _, key := range []string{`"disabledStages":[]`, `"retiredFields":[]`, `"sources":{}`, `"secretsSet":[]`} {
		assert.Contains(t, res.Body.String(), key)
	}

	got.PerItemMicros = 250_000
	got.MonthlyMicros = 0
	res = f.request(http.MethodPut, enrichSettingsPath, o.token, o.gid.String(), got)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	saved := decodeEnrichSettings(t, res)
	assert.Equal(t, 1, saved.Version)
	assert.Equal(t, int64(250_000), saved.PerItemMicros)
	assert.Zero(t, saved.MonthlyMicros)

	res = f.request(http.MethodGet, enrichSettingsPath, o.token, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Equal(t, saved, decodeEnrichSettings(t, res))

	// The version read before that save is now stale.
	got.PerItemMicros = 100_000
	res = f.request(http.MethodPut, enrichSettingsPath, o.token, o.gid.String(), got)
	require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	stored, err := o.a.repos.Enrich.Settings(t.Context(), o.gid)
	require.NoError(t, err)
	assert.Equal(t, int64(250_000), stored.PerItemMicros)
	assert.Equal(t, 1, stored.Version)

	// Another collection of the same owner is untouched.
	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Second collection", o.uid)
	require.NoError(t, err)
	res = f.request(http.MethodGet, enrichSettingsPath, o.token, other.ID.String(), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	second := decodeEnrichSettings(t, res)
	assert.Zero(t, second.Version)
	assert.Equal(t, int64(500_000), second.PerItemMicros)
}

func TestEnrichSettings_RejectsInvalid(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	put := func(edit func(*repo.EnrichSettings)) *httptest.ResponseRecorder {
		s := repo.DefaultEnrichSettings()
		edit(&s)
		return f.request(http.MethodPut, enrichSettingsPath, o.token, o.gid.String(), s)
	}

	res := put(func(s *repo.EnrichSettings) { s.PerItemMicros = s.PerBatchMicros + 1 })
	require.Equal(t, http.StatusUnprocessableEntity, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), "per item ceiling cannot be above the per batch ceiling")

	require.Equal(t, http.StatusUnprocessableEntity, put(func(s *repo.EnrichSettings) { s.DailyMicros = -5 }).Code)
	require.Equal(t, http.StatusUnprocessableEntity, put(func(s *repo.EnrichSettings) { s.Parallelism = 0 }).Code)
	require.Equal(t, http.StatusUnprocessableEntity, put(func(s *repo.EnrichSettings) { s.DisabledStages = []string{"identify"} }).Code)
	// Exa requires a stored secret.
	require.Equal(t, http.StatusUnprocessableEntity, put(func(s *repo.EnrichSettings) {
		s.Sources = map[string]repo.EnrichSourceConfig{"exa": {Enabled: true}}
	}).Code)

	for name, raw := range map[string]string{
		"unknown field": `{"version":0,"parallelism":2,"searchBackend":"exa","inFlight":3}`,
		"not json":      `ceilings`,
		"two documents": `{"parallelism":2,"searchBackend":"exa"}{"parallelism":2}`,
	} {
		req := httptest.NewRequest(http.MethodPut, enrichSettingsPath, strings.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", o.gid.String())
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		o.r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code, name)
	}

	stored, err := o.a.repos.Enrich.Settings(t.Context(), o.gid)
	require.NoError(t, err)
	assert.Zero(t, stored.Version, "nothing invalid was stored")
}

func TestEnrichSettings_SecretsAreNamesOnly(t *testing.T) {
	o := newContactOwner(t, func(c *config.Config) { c.Barcode.TokenDiscogs = "operator-discogs-token" })
	f := connectorFixture{owner: o}
	require.NoError(t, o.a.repos.Enrich.SetSecret(t.Context(), o.gid, "exa", []byte("sealed-exa-fixture")))

	res := f.request(http.MethodGet, enrichSettingsPath, o.token, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Equal(t, []string{"exa"}, decodeEnrichSettings(t, res).SecretsSet)
	assert.NotContains(t, res.Body.String(), "sealed")
	assert.NotContains(t, res.Body.String(), "operator-discogs-token")
	assert.NotContains(t, res.Body.String(), "discogs")

	// A client cannot claim a secret is stored, and what it sends is not kept.
	s := repo.DefaultEnrichSettings()
	s.SecretsSet = []string{"kagi"}
	res = f.request(http.MethodPut, enrichSettingsPath, o.token, o.gid.String(), s)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Equal(t, []string{"exa"}, decodeEnrichSettings(t, res).SecretsSet)
	assert.NotContains(t, res.Body.String(), "sealed")
	assert.NotContains(t, res.Body.String(), "operator-discogs-token")
}

func TestEnrichCache_OwnerOnly(t *testing.T) {
	const path = "/api/v1/enrichment/cache"
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, member := o.member("cache-member@example.test")
	key, err := o.a.services.User.CreateAPIKey(t.Context(), o.uid, repo.APIKeyCreate{Name: "Cache access"})
	require.NoError(t, err)
	for _, token := range []string{member, key.Token} {
		require.Equal(t, http.StatusForbidden, f.request(http.MethodDelete, path, token, o.gid.String(), nil).Code)
	}
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("X-Tenant", o.gid.String())
	req.Header.Set("Origin", "https://unrelated.invalid")
	denied := httptest.NewRecorder()
	o.r.ServeHTTP(denied, req)
	require.Equal(t, http.StatusForbidden, denied.Code)
	res := f.request(http.MethodDelete, path, o.token, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.JSONEq(t, "0", res.Body.String())
}
