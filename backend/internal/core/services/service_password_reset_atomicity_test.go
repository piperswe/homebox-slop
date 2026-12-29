package services

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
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

// Start both operations from the same barrier against separate DB connections.
// A bounded context turns lock-order regressions into deterministic failures.
func raceResetOperations(t *testing.T, first, second func(context.Context) error) [2]error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	start := make(chan struct{})
	result := [2]chan error{make(chan error, 1), make(chan error, 1)}
	go func() { <-start; result[0] <- first(ctx) }()
	go func() { <-start; result[1] <- second(ctx) }()
	close(start)
	var errs [2]error
	for i, ch := range result {
		select {
		case errs[i] = <-ch:
		case <-ctx.Done():
			t.Fatal("credential race did not finish before its deadline")
		}
	}
	return errs
}

func TestPasswordResetTwoLinksRace(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			f.client.Sql().SetMaxOpenConns(4)
			ctx := t.Context()
			usr := resetAtomicityUser(t, f)
			_, first := resetAtomicityToken(t, f, usr.ID)
			_, second := resetAtomicityToken(t, f, usr.ID)
			passwords := [2]string{"fixture-first-new-password", "fixture-second-new-password"}
			outcomes := raceResetOperations(t,
				func(ctx context.Context) error { return f.svc.User.ResetPassword(ctx, first, passwords[0]) },
				func(ctx context.Context) error { return f.svc.User.ResetPassword(ctx, second, passwords[1]) },
			)
			winner := 0
			if outcomes[0] != nil {
				winner = 1
			}
			require.NoError(t, outcomes[winner])
			require.ErrorIs(t, outcomes[1-winner], ErrorPasswordResetInvalid)
			after, err := f.repos.Users.GetOneID(ctx, usr.ID)
			require.NoError(t, err)
			match, _ := hasher.CheckPasswordHashCtx(ctx, passwords[winner], after.PasswordHash)
			require.True(t, match)
			for _, raw := range []string{first, second} {
				_, err := f.repos.PasswordResetTokens.GetValidByHash(ctx, hasher.HashToken(raw))
				require.True(t, ent.IsNotFound(err))
			}
		})
	}
}

func TestResetPasswordAtomicClaimRejectsLoserAfterBothReadToken(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			f.client.Sql().SetMaxOpenConns(4)
			ctx := t.Context()
			account := resetAtomicityUser(t, f)
			_, err := f.svc.User.createSessionToken(ctx, account.ID, false)
			require.NoError(t, err)
			_, raw := resetAtomicityToken(t, f, account.ID)
			recorder := recordCredentialSpans(t)
			var reads atomic.Int32
			release := make(chan struct{})
			type resetRaceKey struct{}
			f.client.PasswordResetTokens.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
				return ent.QuerierFunc(func(ctx context.Context, query ent.Query) (ent.Value, error) {
					out, err := next.Query(ctx, query)
					nodes, ok := out.([]*ent.PasswordResetTokens)
					if ctx.Value(resetRaceKey{}) != true || err != nil || !ok || len(nodes) != 1 {
						return out, err
					}
					if reads.Add(1) == 2 {
						close(release)
					}
					select {
					case <-release:
						return out, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				})
			}))
			passwords := [2]string{"claim-winner-candidate-a", "claim-winner-candidate-b"}
			reset := func(password string) func(context.Context) error {
				return func(ctx context.Context) error {
					return f.svc.User.ResetPassword(context.WithValue(ctx, resetRaceKey{}, true), raw, password)
				}
			}
			outcomes := raceResetOperations(t, reset(passwords[0]), reset(passwords[1]))
			require.EqualValues(t, 2, reads.Load())
			winner := 0
			if outcomes[0] != nil {
				winner = 1
			}
			require.NoError(t, outcomes[winner])
			require.ErrorIs(t, outcomes[1-winner], ErrorPasswordResetInvalid)
			claimsLost := 0
			for _, span := range recorder.Ended() {
				for _, attr := range span.Attributes() {
					if attr.Key == "reset.outcome" && attr.Value.AsString() == "claim_race_lost" {
						claimsLost++
					}
				}
			}
			require.Equal(t, 1, claimsLost)
			require.Zero(t, resetAtomicitySessions(t, f, account.ID))
			_, err = f.repos.PasswordResetTokens.GetValidByHash(ctx, hasher.HashToken(raw))
			require.True(t, ent.IsNotFound(err))
			_, err = f.svc.User.Login(ctx, account.Email, passwords[winner], false)
			require.NoError(t, err)
			_, err = f.svc.User.Login(ctx, account.Email, passwords[1-winner], false)
			require.ErrorIs(t, err, ErrorInvalidLogin)
		})
	}
}

func TestPasswordResetSerializesStaleSessionIssuance(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			f.client.Sql().SetMaxOpenConns(4)
			for _, kind := range []string{"password", "rehash", "refresh", "grant"} {
				t.Run(kind, func(t *testing.T) {
					ctx := t.Context()
					usr := resetAtomicityUser(t, f)
					_, token := resetAtomicityToken(t, f, usr.ID)
					session, err := f.svc.User.createSessionToken(ctx, usr.ID, false)
					require.NoError(t, err)
					rehashed, err := hasher.HashPassword(resetFixturePassword)
					require.NoError(t, err)
					issue := func(ctx context.Context) error {
						switch kind {
						case "password":
							_, err := f.svc.User.Login(ctx, usr.Email, resetFixturePassword, false)
							return err
						case "rehash":
							_, err := f.svc.User.createSessionPair(ctx, usr.ID, false, "", &passwordLoginCheck{usr.PasswordHash, rehashed})
							return err
						case "refresh":
							_, err := f.svc.User.RenewToken(ctx, session.Raw)
							return err
						default:
							raw := hasher.GenerateTokenCtx(ctx)
							return f.repos.AuthTokens.CreateGrantSession(ctx, repo.UserAuthTokenCreate{
								UserID: usr.ID, TokenHash: raw.Hash, ExpiresAt: time.Now().Add(time.Hour),
							}, hasher.HashToken(session.Raw))
						}
					}
					outcomes := raceResetOperations(t,
						func(ctx context.Context) error { return f.svc.User.ResetPassword(ctx, token, resetFixtureNewPassword) },
						issue,
					)
					require.NoError(t, outcomes[0], "reset must succeed without deadlock")
					if outcomes[1] != nil {
						require.True(t, errors.Is(outcomes[1], repo.ErrPasswordChangedSinceAuthentication) ||
							errors.Is(outcomes[1], ErrorInvalidToken) || errors.Is(outcomes[1], ErrorInvalidLogin) ||
							ent.IsNotFound(outcomes[1]), "unexpected issuance error: %v", outcomes[1])
					}
					require.Zero(t, resetAtomicitySessions(t, f, usr.ID), "no stale or pre-reset session can survive the reset")
					require.Error(t, issue(ctx), "a stale verification must not mint another session after reset")
					_, err = f.svc.User.createSessionPair(ctx, usr.ID, false, "", &passwordLoginCheck{verifiedHash: usr.PasswordHash})
					require.ErrorIs(t, err, repo.ErrPasswordChangedSinceAuthentication)
					require.Zero(t, resetAtomicitySessions(t, f, usr.ID))
					_, err = f.svc.User.Login(ctx, usr.Email, resetFixturePassword, false)
					require.ErrorIs(t, err, ErrorInvalidLogin)
					fresh, err := f.svc.User.Login(ctx, usr.Email, resetFixtureNewPassword, false)
					require.NoError(t, err)
					_, err = f.svc.User.GetFullSessionUser(ctx, fresh.Raw)
					require.NoError(t, err)
					require.Equal(t, 2, resetAtomicitySessions(t, f, usr.ID))
				})
			}
		})
	}
}

func TestGrantSessionRechecksFullParentAndOwner(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			ctx := t.Context()
			owner := resetAtomicityUser(t, f)
			other := resetAtomicityUser(t, f)
			session, err := f.svc.User.createSessionToken(ctx, owner.ID, false)
			require.NoError(t, err)
			create := func(uid uuid.UUID, parent string) error {
				raw := hasher.GenerateTokenCtx(ctx)
				return f.repos.AuthTokens.CreateGrantSession(ctx, repo.UserAuthTokenCreate{
					UserID: uid, TokenHash: raw.Hash, ExpiresAt: time.Now().Add(time.Hour),
				}, hasher.HashToken(parent))
			}
			require.True(t, ent.IsNotFound(create(other.ID, session.Raw)))
			require.True(t, ent.IsNotFound(create(owner.ID, session.AttachmentToken)))
			require.Zero(t, resetAtomicitySessions(t, f, other.ID))
			require.Equal(t, 2, resetAtomicitySessions(t, f, owner.ID))
			require.NoError(t, create(owner.ID, session.Raw))
			require.Equal(t, 3, resetAtomicitySessions(t, f, owner.ID))
		})
	}
}
