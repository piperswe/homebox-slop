package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

func fixtureDB(t *testing.T, driver string) *sql.DB {
	t.Helper()
	var db *sql.DB
	var err error
	if driver == config.DriverPostgres {
		dsn := os.Getenv("TEST_POSTGRES_URL")
		if dsn == "" {
			t.Skip("set TEST_POSTGRES_URL to run PostgreSQL fixtures")
		}
		admin, err := sql.Open("pgx", dsn)
		require.NoError(t, err)
		name := "ai_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = admin.Exec("CREATE DATABASE " + name)
		require.NoError(t, err)
		t.Cleanup(func() { _, err := admin.Exec("DROP DATABASE " + name); require.NoError(t, err); _ = admin.Close() })
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		u.Path = "/" + name
		db, err = sql.Open("pgx", u.String())
		require.NoError(t, err)
	} else {
		db, err = sql.Open(driver, filepath.Join(t.TempDir(), "ai.db")+"?_fk=1&_pragma=busy_timeout=5000&_pragma=journal_mode=WAL")
		require.NoError(t, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fs, err := migrations.Migrations(driver)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(driver))
	require.NoError(t, goose.Up(db, driver))
	return db
}

func addScope(t *testing.T, db *sql.DB) Scope {
	t.Helper()
	scope := Scope{Group: uuid.New(), Actor: uuid.New()}
	_, err := db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'AI test','usd')`, scope.Group)
	require.NoError(t, err)
	return scope
}

func testTarget() Target {
	return Target{ID: "text", Provider: protocolOpenAI, Endpoint: "https://example.invalid/v1", Source: sourceSecret, Version: 1, Timeout: 25, Concurrency: 2, Attempts: 1, Features: []string{FeatureSearch}, Data: []string{"query", "name"}}
}

func testDraft() Settings {
	return Settings{Connections: []Connection{{ID: "one", Name: "Test", Provider: "text", Enabled: true, Timeout: 25, Attempts: 1, Concurrency: 1}},
		Profiles:    []Profile{{ID: "p1", Name: "Text", Connection: "one", Model: "Example/Arbitrary", Operation: opEmbed, Dimensions: 2, BatchSize: 8}},
		Assignments: map[string]Assignment{FeatureSearch: {Mode: ModeAssigned, Profile: "p1", Data: []string{"query", "name"}}}}
}

func TestCredentialIsolation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := fixtureDB(t, driver)
			g := testTarget()
			p := Options{}
			s := NewStore(db, p)
			a, b := addScope(t, db), addScope(t, db)
			for _, scope := range []Scope{a, b} {
				testDraftCAS(t, s, scope)
			}
			var stored string
			require.NoError(t, db.QueryRow("SELECT credential FROM ai_secrets WHERE group_id=$1", a.Group).Scan(&stored))
			require.Equal(t, "example-secret", stored)
			state, err := s.Read(t.Context(), a.Group)
			require.NoError(t, err)
			require.NotContains(t, fmt.Sprint(state), stored)
			c := state.Draft.Connections[0]
			changed := g
			changed.Endpoint = "https://another.invalid/v1"
			_, err = s.secret(t.Context(), db, a.Group, c, changed)
			require.ErrorIs(t, err, ErrPolicy)
			_, err = s.SetCredential(t.Context(), a, 2, c.ID, "replacement")
			require.NoError(t, err)
			require.NoError(t, s.retireGroup(t.Context(), a.Group))
			_, err = s.secret(t.Context(), db, a.Group, c, g)
			require.ErrorIs(t, err, ErrPolicy)
			c.CredentialVersion = 3
			key, err := s.secret(t.Context(), db, a.Group, c, g)
			require.NoError(t, err)
			require.Equal(t, "replacement", key)
			_, err = s.secret(t.Context(), db, b.Group, c, g)
			require.ErrorIs(t, err, ErrPolicy)
		})
	}
}

func testDraftCAS(t *testing.T, s *Store, scope Scope) {
	t.Helper()
	ctx := t.Context()
	draft := testDraft()
	c0 := &draft.Connections[0]
	c0.Provider, c0.Endpoint, c0.Source = protocolOpenAI, "https://example.invalid/v1", sourceSecret
	v, err := s.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	require.Equal(t, int64(1), v)
	_, err = s.SaveDraft(ctx, scope, 0, draft)
	require.ErrorIs(t, err, ErrConflict)
	var count int
	require.NoError(t, s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_audit WHERE group_id=$1 AND result='conflict' AND changes='[]'", scope.Group).Scan(&count))
	require.Equal(t, 1, count)
	v, err = s.SetCredential(ctx, scope, v, "one", "example-secret")
	require.NoError(t, err)
	require.Equal(t, int64(2), v)
	st, err := s.Read(ctx, scope.Group)
	require.NoError(t, err)
	require.Zero(t, st.ActiveRevision)
	raw, err := json.Marshal(st)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "example-secret")
	c := st.Draft.Connections[0]
	target, err := s.options.target(scope.Group, c)
	require.NoError(t, err)
	st.Draft.Connections[0].Endpoint = "https://another.invalid/v1"
	_, err = s.SaveDraft(ctx, scope, v, st.Draft)
	require.ErrorIs(t, err, ErrConflict)
	secret, err := s.secret(ctx, s.db, scope.Group, c, target)
	require.NoError(t, err)
	require.Equal(t, "example-secret", secret)
	st.Draft.Connections[0].Endpoint = c.Endpoint
	st.Draft.Connections[0].CredentialVersion = 1
	_, err = s.SaveDraft(ctx, scope, v, st.Draft)
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, s.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM ai_audit WHERE group_id=$1 AND result='ok'", scope.Group).Scan(&count))
	require.Equal(t, 2, count)
}

func TestObsoleteSettingsStayManaged(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			db := fixtureDB(t, driver)
			scope := addScope(t, db)
			const old = `{"connections":[{"id":"one","grant":"old","enabled":true,"credentialVersion":1}],"profiles":[{"id":"p","connection":"one","operation":"decisions","model":"old"}],"assignments":{"tags":{"mode":"assigned","profile":"p","data":["name","paths"]}}}`
			_, err := db.Exec("INSERT INTO ai_settings(group_id,version,active_revision,draft) VALUES($1,1,1,$2)", scope.Group, old)
			require.NoError(t, err)
			_, err = db.Exec("INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,1,1,$2)", scope.Group, old)
			require.NoError(t, err)
			rt := NewRuntime(NewStore(db, Options{ManualOnly: true}), nil)
			snap, err := rt.Resolve(ctx, scope)
			require.NoError(t, err)
			require.True(t, snap.Managed)
			_, err = snap.Lookup(ctx, FeatureTags, "")
			require.ErrorIs(t, err, ErrPolicy)
			for _, draft := range []string{old, `{"assignments":{"tags":{"mode":"inherited"}}}`} {
				_, err = db.Exec("UPDATE ai_settings SET draft=$1 WHERE group_id=$2", draft, scope.Group)
				require.NoError(t, err)
				state, err := rt.Read(ctx, scope.Group)
				require.NoError(t, err)
				require.Empty(t, state.Draft)
			}
			next := Settings{Connections: []Connection{{ID: "one", Name: "Home", Provider: providerRouter, Endpoint: "https://openrouter.ai/api/v1", Source: sourceSecret, Enabled: true, Timeout: 25, Attempts: 1, Concurrency: 1}}}
			v, err := rt.SaveDraft(ctx, scope, 1, next)
			require.NoError(t, err)
			v, err = rt.SetCredential(ctx, scope, v, "one", "new-key")
			require.NoError(t, err)
			plan, err := rt.Plan(ctx, scope, v, false)
			require.NoError(t, err)
			require.Empty(t, plan.Blocked)
			v, err = rt.Apply(ctx, scope, Approval{Version: v, Digest: plan.Digest, Clear: true}, false)
			require.NoError(t, err)
			state, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			require.Equal(t, v, state.ActiveRevision)
			require.Equal(t, providerRouter, state.Active.Connections[0].Provider)
		})
	}
}
