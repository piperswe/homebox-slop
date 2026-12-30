package repo

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// testEnv is one database with a collection and a user in it. Tests that must
// hold on both dialects run once per environment.
type testEnv struct {
	dialect string
	client  *ent.Client
	repos   *AllRepos
	group   Group
	user    UserOut
}

func sqliteEnv() testEnv {
	return testEnv{dialect: config.DriverSqlite3, client: tClient, repos: tRepos, group: tGroup, user: tUser}
}

// postgresEnv builds the schema in a database of its own on the server named
// by TEST_POSTGRES_URL, and skips the test when the variable is not set.
func postgresEnv(t *testing.T) testEnv {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_URL to a disposable PostgreSQL server with a CREATEDB role")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	database := "inventory_repo_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+database)
	require.NoError(t, err)
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	parsed.Path = "/" + database
	db, err := sql.Open("pgx", parsed.String())
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() {
		_ = client.Close()
		_, err := admin.ExecContext(ctx, "DROP DATABASE "+database+" WITH (FORCE)")
		require.NoError(t, err)
	})
	require.NoError(t, client.Schema.Create(ctx))
	repos := New(client, tbus, config.Storage{PrefixPath: "/", ConnString: "file://" + os.TempDir()},
		"mem://{{ .Topic }}", config.Thumbnail{}, nil)
	group, err := repos.Groups.GroupCreate(ctx, "postgres-group", uuid.Nil)
	require.NoError(t, err)
	owner := userFactory()
	owner.DefaultGroupID = group.ID
	user, err := repos.Users.Create(ctx, owner)
	require.NoError(t, err)
	return testEnv{dialect: config.DriverPostgres, client: client, repos: repos, group: group, user: user}
}

// onBothDialects runs fn against SQLite and, when a server is configured,
// PostgreSQL.
func onBothDialects(t *testing.T, fn func(t *testing.T, env testEnv)) {
	t.Helper()
	t.Run(config.DriverSqlite3, func(t *testing.T) { fn(t, sqliteEnv()) })
	t.Run(config.DriverPostgres, func(t *testing.T) { fn(t, postgresEnv(t)) })
}

// item creates an item in a new container, with no history of its own.
func (env testEnv) item(t *testing.T, name string) EntityOut {
	t.Helper()
	ctx := WithoutHistory(context.Background())
	containerType, err := env.repos.EntityTypes.GetDefault(ctx, env.group.ID, true)
	require.NoError(t, err)
	itemType, err := env.repos.EntityTypes.GetDefault(ctx, env.group.ID, false)
	require.NoError(t, err)
	container, err := env.repos.Entities.Create(ctx, env.group.ID, EntityCreate{Name: name + " shelf", EntityTypeID: containerType.ID})
	require.NoError(t, err)
	out, err := env.repos.Entities.Create(ctx, env.group.ID, EntityCreate{Name: name, EntityTypeID: itemType.ID, ParentID: container.ID})
	require.NoError(t, err)
	return out
}

func (env testEnv) location(t *testing.T, name string) EntityOut {
	t.Helper()
	ctx := WithoutHistory(context.Background())
	containerType, err := env.repos.EntityTypes.GetDefault(ctx, env.group.ID, true)
	require.NoError(t, err)
	out, err := env.repos.Entities.Create(ctx, env.group.ID, EntityCreate{Name: name, EntityTypeID: containerType.ID})
	require.NoError(t, err)
	return out
}

func (env testEnv) reload(t *testing.T, id uuid.UUID) EntityOut {
	t.Helper()
	out, err := env.repos.Entities.GetOneByGroup(context.Background(), env.group.ID, id)
	require.NoError(t, err)
	return out
}

// history returns every row of an item, oldest first.
func (env testEnv) history(t *testing.T, id uuid.UUID) []ItemChange {
	t.Helper()
	var all []ItemChange
	cursor := ""
	for {
		page, err := env.repos.ItemHistory.List(context.Background(), env.group.ID, id, cursor, 200)
		require.NoError(t, err)
		all = append(all, page.Changes...)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

// inTx runs fn in a transaction on env's client and commits it.
func (env testEnv) inTx(ctx context.Context, t *testing.T, fn func(ctx context.Context, tx *ent.Tx) error) error {
	t.Helper()
	tx, err := env.client.Tx(ctx)
	require.NoError(t, err)
	if err := fn(ctx, tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
