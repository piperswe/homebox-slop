package services

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestUserIdentityRepositoryInvariants(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			const password = "synthetic fixture password"
			const mixed = "LeGaCy@ExAmPlE.invalid"
			fixture := func(t *testing.T) (garageFixture, repo.UserOut, repo.UserOut) {
				t.Helper()
				// The migrated auth fixture uses Ent's exact SQLite dialect name for
				// integer auth-role IDs, as production does.
				f := resetAtomicityFixture(t, driver)
				ctx := t.Context()
				register := func(name, email string) repo.UserOut {
					t.Helper()
					u, err := f.svc.User.RegisterUser(ctx, UserRegistration{Name: name, Email: email, Password: password})
					require.NoError(t, err)
					return u
				}
				legacy := register("Legacy", "legacy@example.invalid")
				other := register("Other", "other@example.invalid")
				require.NoError(t, f.client.User.UpdateOneID(legacy.ID).SetEmail(mixed).Exec(ctx))
				return f, legacy, other
			}

			t.Run("create cannot duplicate legacy case variant", func(t *testing.T) {
				f, legacy, _ := fixture(t)
				_, err := f.svc.User.RegisterUser(t.Context(), UserRegistration{Name: "Duplicate", Email: strings.ToLower(mixed), Password: password})
				require.ErrorIs(t, err, repo.ErrUserEmailConflict)
				for _, email := range []string{mixed, strings.ToLower(mixed)} {
					found, err := f.repos.Users.GetOneEmail(t.Context(), email)
					require.NoError(t, err)
					require.Equal(t, legacy.ID, found.ID)
					require.Equal(t, mixed, found.Email)
					found, err = f.repos.Users.GetOneEmailNoEdges(t.Context(), email)
					require.NoError(t, err)
					require.Equal(t, legacy.ID, found.ID)
					tokens, err := f.svc.User.Login(t.Context(), email, password, false)
					require.NoError(t, err)
					require.NotEmpty(t, tokens.Raw)
				}
			})
			t.Run("update cannot duplicate legacy case variant", func(t *testing.T) {
				f, _, other := fixture(t)
				require.ErrorIs(t, f.repos.Users.Update(t.Context(), other.ID, repo.UserUpdate{Name: "Modified", Email: strings.ToLower(mixed)}), repo.ErrUserEmailConflict)
				found, err := f.repos.Users.GetOneID(t.Context(), other.ID)
				require.NoError(t, err)
				require.Equal(t, other.Email, found.Email)
				require.Equal(t, other.Name, found.Name)
			})
			t.Run("OIDC create cannot duplicate legacy case variant", func(t *testing.T) {
				f, _, other := fixture(t)
				_, err := f.repos.Users.CreateWithOIDC(t.Context(), repo.UserCreate{Name: "OIDC duplicate", Email: strings.ToLower(mixed), DefaultGroupID: other.DefaultGroupID}, "https://issuer.example.invalid", "fixture")
				require.ErrorIs(t, err, repo.ErrUserEmailConflict)
			})
			t.Run("self case variant remains valid", func(t *testing.T) {
				f, legacy, _ := fixture(t)
				// Allow a legitimate self-update to normalize its own existing mixed-case email.
				require.NoError(t, f.repos.Users.Update(t.Context(), legacy.ID, repo.UserUpdate{Name: "Updated legacy", Email: mixed}))
				found, err := f.repos.Users.GetOneID(t.Context(), legacy.ID)
				require.NoError(t, err)
				require.Equal(t, "Updated legacy", found.Name)
				require.Equal(t, strings.ToLower(mixed), found.Email)
			})
			t.Run("existing ambiguous legacy rows remain distinct", func(t *testing.T) {
				f, legacy, other := fixture(t)
				// Model an already-existing duplicate, not one created via the fixed API.
				require.NoError(t, f.client.User.UpdateOneID(other.ID).SetEmail(strings.ToLower(mixed)).Exec(t.Context()))
				_, err := f.repos.Users.GetOneEmail(t.Context(), mixed)
				require.True(t, ent.IsNotSingular(err), "ambiguous lookup must not select an arbitrary account: %v", err)
				_, err = f.svc.User.Login(t.Context(), mixed, password, false)
				require.ErrorIs(t, err, ErrorInvalidLogin)
				require.ErrorIs(t, f.repos.Users.Update(t.Context(), legacy.ID, repo.UserUpdate{Name: legacy.Name, Email: mixed}), repo.ErrUserEmailConflict)
				// Explicitly changing one identified account can resolve the collision
				// without guessing which user owns the email or merging any records.
				require.NoError(t, f.repos.Users.Update(t.Context(), other.ID, repo.UserUpdate{Name: other.Name, Email: other.Email}))
				for _, expected := range []repo.UserOut{legacy, other} {
					found, err := f.repos.Users.GetOneID(t.Context(), expected.ID)
					require.NoError(t, err)
					require.Equal(t, expected.DefaultGroupID, found.DefaultGroupID)
					require.Equal(t, expected.GroupIDs, found.GroupIDs)
				}
				tokens, err := f.svc.User.Login(t.Context(), mixed, password, false)
				require.NoError(t, err)
				require.NotEmpty(t, tokens.Raw)
			})
			t.Run("missing user rejects update", func(t *testing.T) {
				f, _, _ := fixture(t)
				err := f.repos.Users.Update(t.Context(), uuid.New(), repo.UserUpdate{Name: "Missing", Email: "missing@example.invalid"})
				require.True(t, ent.IsNotFound(err), "expected not-found, got %v", err)
			})
			t.Run("default group requires membership", func(t *testing.T) {
				f, legacy, other := fixture(t)
				member, err := f.repos.Groups.GroupCreate(t.Context(), "Another owned group", legacy.ID)
				require.NoError(t, err)
				require.NoError(t, f.repos.Users.UpdateDefaultGroup(t.Context(), legacy.ID, member.ID))
				for _, unavailable := range []uuid.UUID{other.DefaultGroupID, uuid.New()} {
					err := f.repos.Users.UpdateDefaultGroup(t.Context(), legacy.ID, unavailable)
					require.True(t, ent.IsNotFound(err), "expected not-found, got %v", err)
					found, err := f.repos.Users.GetOneID(t.Context(), legacy.ID)
					require.NoError(t, err)
					require.Equal(t, member.ID, found.DefaultGroupID)
				}
			})
			t.Run("default group cannot race membership revocation", func(t *testing.T) {
				f, legacy, other := fixture(t)
				ctx := t.Context()
				require.NoError(t, f.client.UserGroup.Create().SetUserID(legacy.ID).SetGroupID(other.DefaultGroupID).SetRole(usergroup.RoleUser).Exec(ctx))
				start := make(chan struct{})
				selected, removed := make(chan error, 1), make(chan error, 1)
				go func() {
					<-start
					selected <- f.repos.Users.UpdateDefaultGroup(ctx, legacy.ID, other.DefaultGroupID)
				}()
				go func() {
					<-start
					_, err := f.repos.Groups.RemoveMember(ctx, other.DefaultGroupID, legacy.ID, other.ID)
					removed <- err
				}()
				close(start)
				require.NoError(t, <-removed)
				if err := <-selected; err != nil {
					require.True(t, ent.IsNotFound(err), "unexpected selection error: %v", err)
				}
				found, err := f.repos.Users.GetOneID(ctx, legacy.ID)
				require.NoError(t, err)
				require.Equal(t, legacy.DefaultGroupID, found.DefaultGroupID)
				require.NotContains(t, found.GroupIDs, other.DefaultGroupID)
			})
		})
	}
}
