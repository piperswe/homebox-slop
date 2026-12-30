package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestAIAdministrationOwner(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	o.a.services.AI = ai.NewRuntime(ai.NewStore(o.a.db.Sql(), ai.Options{}), embed.NewInferenceLimits(2))
	_, member := o.member("ai-member@example.test")
	key, err := o.a.services.User.CreateAPIKey(t.Context(), o.uid, repo.APIKeyCreate{Name: "AI admin denial"})
	require.NoError(t, err)
	const path = "/api/v1/groups/ai"
	for _, token := range []string{member, key.Token} {
		require.Equal(t, 403, f.request(http.MethodGet, path+"/providers", token, o.gid.String(), nil).Code)
		require.Equal(t, 403, f.request(http.MethodPost, path+"/apply", token, o.gid.String(), ai.Approval{}).Code)
	}
	res := f.request(http.MethodGet, path+"/providers", o.token, o.gid.String(), nil)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	req := httptest.NewRequest(http.MethodPut, path+"/draft", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("X-Tenant", o.gid.String())
	req.Header.Set("Origin", "https://unrelated.invalid")
	req.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	o.r.ServeHTTP(denied, req)
	require.Equal(t, 403, denied.Code)
}

// A rejected setting reaches the owner with its code, field and limits, and
// an ordinary conflict or missing resource keeps the bare message.
func TestAIProblemsReachTheOwner(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	o.a.services.AI = ai.NewRuntime(ai.NewStore(o.a.db.Sql(), ai.Options{}), embed.NewInferenceLimits(2))
	migrationFS, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	for _, name := range []string{"20261225000000_add_entity_embeddings.sql", "20261230000001_add_grounded_photo_vectors.sql", "20261231000042_ai_settings.sql", "20261231000043_ai_generations.sql", "20261231000045_household_ai.sql", "20261231000054_ai_settlements.sql"} {
		raw, err := fs.ReadFile(migrationFS, "sqlite3/"+name)
		require.NoError(t, err)
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		_, err = o.a.db.Sql().ExecContext(t.Context(), up)
		require.NoError(t, err, name)
	}
	const path = "/api/v1/groups/ai"
	const marker = "sk-SECRETMARKER"
	draft := func() ai.Settings {
		return ai.Settings{
			Connections: []ai.Connection{{ID: "one", Name: "Main", Provider: "openai", Endpoint: "https://api.example.com/v1", Source: "secret", Enabled: true, Timeout: 30, Attempts: 1, Concurrency: 1}},
			Profiles:    []ai.Profile{},
			Assignments: map[string]ai.Assignment{},
		}
	}
	type body struct {
		Error  string            `json:"error"`
		Code   string            `json:"code"`
		Field  string            `json:"field"`
		Params map[string]string `json:"params"`
	}
	save := func(version int64, s ai.Settings) (int, body, string) {
		res := f.request(http.MethodPut, path+"/draft", o.token, o.gid.String(), v1.AIDraft{AIVersion: v1.AIVersion{Version: version}, Draft: s})
		var out body
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out, res.Body.String()
	}

	bad := draft()
	bad.Connections[0].Name = marker + "\n"
	code, out, raw := save(0, bad)
	require.Equal(t, 422, code, raw)
	require.Equal(t, body{"A connection needs a name of at most 256 characters.", "connection.name", "connections[0].name", nil}, out)
	require.NotContains(t, raw, marker)

	bad = draft()
	bad.Connections[0].Timeout = 999
	code, out, raw = save(0, bad)
	require.Equal(t, 403, code, raw)
	require.Equal(t, "connection.timeout", out.Code)
	require.Equal(t, "connections[0].timeout", out.Field)
	require.Equal(t, map[string]string{"min": "1", "max": "300"}, out.Params)

	bad = draft()
	bad.Profiles = []ai.Profile{{ID: "p1", Name: "Text", Connection: "gone", Model: "m", Operation: "embeddings", Dimensions: 8, BatchSize: 8}}
	code, out, raw = save(0, bad)
	require.Equal(t, 404, code, raw)
	require.Equal(t, "profile.connection", out.Code)
	require.Equal(t, "profiles[0].connection", out.Field)

	code, _, raw = save(0, draft())
	require.Equal(t, 200, code, raw)

	bad = draft()
	bad.Connections[0].Endpoint = "https://other-host.example.com/v1"
	code, out, raw = save(1, bad)
	require.Equal(t, 409, code, raw)
	require.Equal(t, "connection.destination_locked", out.Code)
	require.Equal(t, "connections[0].endpoint", out.Field)
	require.NotContains(t, raw, "other-host")

	// Unstructured: a stale version, an unknown profile and a malformed body.
	code, out, raw = save(0, draft())
	require.Equal(t, 409, code, raw)
	require.Empty(t, out.Code)
	require.NotEmpty(t, out.Error)
	res := f.request(http.MethodPut, path+"/profiles/none/overrides", o.token, o.gid.String(), v1.AIOverride{AIVersion: v1.AIVersion{Version: 1}, Field: "vision", Value: "supported", Reason: "why"})
	require.Equal(t, 404, res.Code, res.Body.String())
	require.NotContains(t, res.Body.String(), `"code"`)
	res = f.request(http.MethodPut, path+"/draft", o.token, o.gid.String(), map[string]any{"unknown": true})
	require.Equal(t, 422, res.Code, res.Body.String())
	require.NotContains(t, res.Body.String(), `"code"`)

	res = f.request(http.MethodGet, path+"/usage?principal="+marker, o.token, o.gid.String(), nil)
	require.Equal(t, 422, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), `"code":"usage.member"`)
	require.NotContains(t, res.Body.String(), marker)
	res = f.request(http.MethodGet, path+"/usage?from=2026-13-40", o.token, o.gid.String(), nil)
	require.Contains(t, res.Body.String(), `"code":"usage.date"`)
	require.Contains(t, res.Body.String(), `"field":"from"`)
}
