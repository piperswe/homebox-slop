package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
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

func testGrant() Grant {
	return Grant{ID: "text", Provider: protocolOpenAI, Endpoint: "https://example.invalid/v1", Source: sourceSecret, Groups: []string{"*"}, Version: 1, Timeout: 25, Concurrency: 2, Attempts: 1, Features: []string{FeatureSearch}, Data: []string{"query", "name"}}
}

func testDraft() Settings {
	return Settings{Connections: []Connection{{ID: "one", Name: "Test", Grant: "text", Enabled: true, Timeout: 25, Attempts: 1, Concurrency: 1}},
		Profiles:    []Profile{{ID: "p1", Name: "Text", Connection: "one", Model: "Example/Arbitrary", Operation: opEmbed, Dimensions: 2, BatchSize: 8}},
		Assignments: map[string]Assignment{FeatureSearch: {Mode: ModeAssigned, Profile: "p1", Data: []string{"query", "name"}}}}
}

func TestCredentialIsolation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := fixtureDB(t, driver)
			g := testGrant()
			p := Policy{Enabled: true, key: bytes.Repeat([]byte{1}, 32), Grants: []Grant{g}}
			s := NewStore(db, p)
			a, b := addScope(t, db), addScope(t, db)
			for _, scope := range []Scope{a, b} {
				testDraftCAS(t, s, scope)
			}
			const encrypted = "SELECT ciphertext FROM ai_secrets WHERE group_id=$1"
			var aCipher, bCipher string
			require.NoError(t, db.QueryRow(encrypted, a.Group).Scan(&aCipher))
			require.NoError(t, db.QueryRow(encrypted, b.Group).Scan(&bCipher))
			require.NotEqual(t, aCipher, bCipher)
			require.NotContains(t, aCipher, "example-secret")
			_, err := db.Exec("UPDATE ai_secrets SET ciphertext=$1 WHERE group_id=$2", aCipher, b.Group)
			require.NoError(t, err)
			state, err := s.Read(t.Context(), b.Group)
			require.NoError(t, err)
			require.True(t, state.Recovery)
			state, err = s.Read(t.Context(), a.Group)
			require.NoError(t, err)
			require.False(t, state.Recovery)
			c := state.Draft.Connections[0]
			changed := g
			changed.Endpoint = "https://another.invalid/v1"
			_, err = s.secret(t.Context(), db, a.Group, c, changed)
			require.ErrorIs(t, err, ErrPolicy)
			p.key = nil
			lost := NewStore(db, p)
			state, err = lost.Read(t.Context(), a.Group)
			require.NoError(t, err)
			require.True(t, state.Recovery)
			_, err = lost.SetCredential(t.Context(), a, 2, c.ID, "replacement")
			require.ErrorIs(t, err, ErrKey)
			_, err = s.SetCredential(t.Context(), a, 2, c.ID, "replacement")
			require.NoError(t, err)
			require.NoError(t, s.retireGroup(t.Context(), a.Group))
			_, err = s.secret(t.Context(), db, a.Group, c, g)
			require.ErrorIs(t, err, ErrPolicy)
			c.CredentialVersion = 3
			key, err := s.secret(t.Context(), db, a.Group, c, g)
			require.NoError(t, err)
			require.Equal(t, "replacement", key)
		})
	}
}

func testDraftCAS(t *testing.T, s *Store, scope Scope) {
	t.Helper()
	ctx := t.Context()
	v, err := s.SaveDraft(ctx, scope, 0, testDraft())
	require.NoError(t, err)
	require.Equal(t, int64(1), v)
	_, err = s.SaveDraft(ctx, scope, 0, testDraft())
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
	secret, err := s.secret(ctx, s.db, scope.Group, c, s.policy.Grants[0])
	require.NoError(t, err)
	require.Equal(t, "example-secret", secret)
	st.Draft.Connections[0].CredentialVersion = 1
	_, err = s.SaveDraft(ctx, scope, v, st.Draft)
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, s.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM ai_audit WHERE group_id=$1 AND result='ok'", scope.Group).Scan(&count))
	require.Equal(t, 2, count)
}
