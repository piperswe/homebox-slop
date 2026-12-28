package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestAccountWritesRejectCaseVariantsOfLegacyEmail(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			f.client.Sql().SetMaxOpenConns(4)
			ctx := t.Context()
			legacy := resetAtomicityUser(t, f)
			other := resetAtomicityUser(t, f)
			legacyEmail := "Legacy-" + legacy.Email
			require.NoError(t, f.client.User.UpdateOneID(legacy.ID).SetEmail(legacyEmail).Exec(ctx))
			canonical := strings.ToLower(legacyEmail)

			outcomes := raceResetOperations(t,
				func(ctx context.Context) error {
					_, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Duplicate", Email: canonical, DefaultGroupID: other.DefaultGroupID})
					return err
				},
				func(ctx context.Context) error {
					return f.repos.Users.Update(ctx, other.ID, repo.UserUpdate{Name: other.Name, Email: canonical})
				},
			)
			for _, err := range outcomes {
				require.ErrorIs(t, err, repo.ErrUserEmailConflict)
			}
			tokens, err := f.svc.User.Login(ctx, canonical, resetFixturePassword, false)
			require.NoError(t, err)
			account, err := f.svc.User.GetSelf(ctx, tokens.Raw)
			require.NoError(t, err)
			require.Equal(t, legacy.ID, account.ID)
			require.NoError(t, f.repos.Users.Update(ctx, legacy.ID, repo.UserUpdate{Name: legacy.Name, Email: strings.ToUpper(legacyEmail)}))
			saved, err := f.repos.Users.GetOneID(ctx, legacy.ID)
			require.NoError(t, err)
			require.Equal(t, canonical, saved.Email)
		})
	}
}

func TestRegistrationPasswordMinimumCountsCodePoints(t *testing.T) {
	ctx := t.Context()
	registration := UserRegistration{Name: "Unicode password fixture", Email: "unicode-password@example.invalid", Password: "漢字語"}
	_, err := tSvc.User.RegisterUser(ctx, registration)
	require.ErrorIs(t, err, ErrorPasswordTooShort)
	registration.Password = "漢字語かな字"
	account, err := tSvc.User.RegisterUser(ctx, registration)
	require.NoError(t, err)
	require.NotEmpty(t, account.ID)
	_, err = tSvc.User.Login(ctx, registration.Email, registration.Password, false)
	require.NoError(t, err)
}

func TestTokenRolesExpireAndFailedRoleCreationRollsBack(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			ctx := t.Context()
			account := resetAtomicityUser(t, f)
			token := hasher.GenerateTokenCtx(ctx)
			proposed := repo.UserAuthTokenCreate{UserID: account.ID, TokenHash: token.Hash, ExpiresAt: time.Now().Add(time.Hour)}
			_, err := f.repos.AuthTokens.CreateToken(ctx, proposed, authroles.Role("invalid"))
			require.Error(t, err)
			require.Zero(t, resetAtomicitySessions(t, f, account.ID))
			rows, err := f.client.AuthRoles.Query().Count(ctx)
			require.NoError(t, err)
			require.Zero(t, rows)

			saved, err := f.repos.AuthTokens.CreateToken(ctx, proposed, authroles.RoleUser)
			require.NoError(t, err)
			roles, err := f.repos.AuthTokens.GetRoles(ctx, token.Raw)
			require.NoError(t, err)
			require.True(t, roles.Contains(authroles.RoleUser.String()))
			require.NoError(t, f.client.AuthTokens.Update().Where(authtokens.Token(saved.TokenHash)).SetExpiresAt(time.Now().Add(-time.Minute)).Exec(ctx))
			roles, err = f.repos.AuthTokens.GetRoles(ctx, token.Raw)
			require.NoError(t, err)
			require.False(t, roles.Contains(authroles.RoleUser.String()))
		})
	}
}

func TestUnusableLastPasskeyCanBeRemoved(t *testing.T) {
	ctx := t.Context()
	group, err := tRepos.Groups.GroupCreate(ctx, "Passkey cleanup fixture", uuid.Nil)
	require.NoError(t, err)
	account, err := tRepos.Users.Create(ctx, repo.UserCreate{
		Name: "Passkey only", Email: "passkey-cleanup@example.invalid", DefaultGroupID: group.ID,
	})
	require.NoError(t, err)
	credential, err := tRepos.Passkeys.CreateCredential(ctx, account.ID, "Existing key", webauthn.Credential{
		ID: []byte("existing-key"), PublicKey: []byte("only stored for this test"),
	})
	require.NoError(t, err)
	options := config.Options{AllowLocalLogin: true}
	active := NewPasskeyService(tRepos, tSvc.User, config.PasskeysConf{
		Enabled: true, RPID: "localhost", RPOrigins: []string{"http://localhost:7745"},
		ChallengeTTL: time.Minute,
	}, options, config.OIDCConf{})
	require.True(t, active.Initialized())
	require.ErrorIs(t, active.Delete(ctx, account.ID, credential.ID, false), repo.ErrPasskeyLastSignInMethod)
	unavailable := NewPasskeyService(tRepos, tSvc.User, config.PasskeysConf{Enabled: true}, options, config.OIDCConf{})
	require.False(t, unavailable.Initialized())
	require.NoError(t, unavailable.Delete(ctx, account.ID, credential.ID, false))
}

func TestSimultaneousProfilePatchesPreserveOmittedFields(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			f.client.Sql().SetMaxOpenConns(4)
			account := resetAtomicityUser(t, f)
			name, email := "Changed name", "profile-patch@example.invalid"
			for _, err := range raceResetOperations(t,
				func(ctx context.Context) error {
					_, err := f.svc.User.PatchSelf(ctx, account.ID, repo.UserPatch{Name: &name})
					return err
				},
				func(ctx context.Context) error {
					_, err := f.svc.User.PatchSelf(ctx, account.ID, repo.UserPatch{Email: &email})
					return err
				},
			) {
				require.NoError(t, err)
			}
			saved, err := f.repos.Users.GetOneID(t.Context(), account.ID)
			require.NoError(t, err)
			require.Equal(t, name, saved.Name)
			require.Equal(t, email, saved.Email)
		})
	}
}
