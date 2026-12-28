package services

import (
	"os"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const resetFixturePassword = "fixture-old-password"
const resetFixtureNewPassword = "fixture-new-password"

func resetAtomicityFixture(t *testing.T, driver string) garageFixture {
	t.Helper()
	f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	// The Garage fixture historically trims "sqlite3" to "sqlite" when
	// constructing Ent. AuthRoles has a database-generated integer ID; use
	// the actual SQLite dialect name so Ent selects its LastInsertId path.
	if driver == config.DriverSqlite3 {
		f.client = ent.NewClient(ent.Driver(entsql.OpenDB(driver, f.client.Sql())))
		storage := config.Storage{ConnString: "file://" + t.TempDir()}
		f.repos = repo.New(f.client, nil, storage, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
		f.svc.User = &UserService{repos: f.repos}
	}
	return f
}

func resetAtomicityUser(t *testing.T, f garageFixture) repo.UserOut {
	t.Helper()
	group, err := f.repos.Groups.GroupCreate(t.Context(), "Reset atomicity fixture", uuid.Nil)
	require.NoError(t, err)
	hash, err := hasher.HashPassword(resetFixturePassword)
	require.NoError(t, err)
	usr, err := f.repos.Users.Create(t.Context(), repo.UserCreate{
		Name: "Reset atomicity fixture", Email: uuid.NewString() + "@example.invalid",
		Password: &hash, DefaultGroupID: group.ID, IsOwner: true,
	})
	require.NoError(t, err)
	return usr
}

func resetAtomicityToken(t *testing.T, f garageFixture, uid uuid.UUID) (repo.PasswordResetToken, string) {
	t.Helper()
	raw := hasher.GenerateTokenCtx(t.Context())
	token, err := f.repos.PasswordResetTokens.Create(t.Context(), uid, raw.Hash, time.Now().Add(time.Hour))
	require.NoError(t, err)
	return token, raw.Raw
}

func resetAtomicitySessions(t *testing.T, f garageFixture, uid uuid.UUID) int {
	t.Helper()
	count, err := f.client.AuthTokens.Query().Where(authtokens.HasUserWith(user.ID(uid))).Count(t.Context())
	require.NoError(t, err)
	return count
}

func TestResetPasswordSuccessInvalidatesOtherOutstandingTokens(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			ctx := t.Context()
			usr := resetAtomicityUser(t, f)
			other := resetAtomicityUser(t, f)
			_, older := resetAtomicityToken(t, f, usr.ID)
			_, current := resetAtomicityToken(t, f, usr.ID)
			_, unrelated := resetAtomicityToken(t, f, other.ID)
			_, err := f.svc.User.createSessionToken(ctx, usr.ID, false)
			require.NoError(t, err)
			_, err = f.svc.User.createSessionToken(ctx, other.ID, false)
			require.NoError(t, err)
			require.NoError(t, f.svc.User.ResetPassword(ctx, current, resetFixtureNewPassword))
			require.ErrorIs(t, f.svc.User.ResetPassword(ctx, older, "fixture-replay-password"), ErrorPasswordResetInvalid)
			_, err = f.repos.PasswordResetTokens.GetValidByHash(ctx, hasher.HashToken(unrelated))
			require.NoError(t, err)
			require.Zero(t, resetAtomicitySessions(t, f, usr.ID))
			require.Equal(t, 2, resetAtomicitySessions(t, f, other.ID))
			after, err := f.repos.Users.GetOneID(ctx, usr.ID)
			require.NoError(t, err)
			match, _ := hasher.CheckPasswordHashCtx(ctx, resetFixtureNewPassword, after.PasswordHash)
			require.True(t, match)
		})
	}
}

func TestResetPasswordDoesNotReportSuccessWhenSessionRevocationFails(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			ctx := t.Context()
			usr := resetAtomicityUser(t, f)
			_, older := resetAtomicityToken(t, f, usr.ID)
			_, current := resetAtomicityToken(t, f, usr.ID)
			_, err := f.svc.User.createSessionToken(ctx, usr.ID, false)
			require.NoError(t, err)
			db := f.client.Sql()
			if driver == config.DriverPostgres {
				_, err := db.ExecContext(ctx, `CREATE FUNCTION fixture_revoke_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture revocation failure'; END $$`)
				require.NoError(t, err)
				_, err = db.ExecContext(ctx, `CREATE TRIGGER fixture_revoke_failure BEFORE DELETE ON auth_tokens FOR EACH ROW EXECUTE FUNCTION fixture_revoke_failure()`)
				require.NoError(t, err)
			} else {
				_, err := db.ExecContext(ctx, `CREATE TRIGGER fixture_revoke_failure BEFORE DELETE ON auth_tokens BEGIN SELECT RAISE(ABORT, 'fixture revocation failure'); END`)
				require.NoError(t, err)
			}
			require.Error(t, f.svc.User.ResetPassword(ctx, current, resetFixtureNewPassword))
			after, err := f.repos.Users.GetOneID(ctx, usr.ID)
			require.NoError(t, err)
			require.Equal(t, usr.PasswordHash, after.PasswordHash)
			require.Equal(t, 2, resetAtomicitySessions(t, f, usr.ID))
			for _, raw := range []string{current, older} {
				_, err := f.repos.PasswordResetTokens.GetValidByHash(ctx, hasher.HashToken(raw))
				require.NoError(t, err, "failed reset must not consume any token")
			}
			drop := "DROP TRIGGER fixture_revoke_failure"
			if driver == config.DriverPostgres {
				drop += " ON auth_tokens"
			}
			_, err = db.ExecContext(ctx, drop)
			require.NoError(t, err)
			require.NoError(t, f.svc.User.ResetPassword(ctx, current, resetFixtureNewPassword))
			require.Zero(t, resetAtomicitySessions(t, f, usr.ID))
			for _, raw := range []string{current, older} {
				_, err := f.repos.PasswordResetTokens.GetValidByHash(ctx, hasher.HashToken(raw))
				require.True(t, ent.IsNotFound(err))
			}
		})
	}
}
