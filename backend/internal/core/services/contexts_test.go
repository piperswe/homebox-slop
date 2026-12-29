package services

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func Test_SetAuthContext(t *testing.T) {
	user := &repo.UserOut{
		ID: uuid.New(),
	}

	token := uuid.New().String()

	ctx := SetUserCtx(context.Background(), user, token)

	ctxUser := UseUserCtx(ctx)

	assert.NotNil(t, ctxUser)
	assert.Equal(t, user.ID, ctxUser.ID)

	ctxUserToken := UseTokenCtx(ctx)
	assert.NotEmpty(t, ctxUserToken)
}

func Test_SetAuthContext_Nulls(t *testing.T) {
	ctx := SetUserCtx(context.Background(), nil, "")

	ctxUser := UseUserCtx(ctx)

	assert.Nil(t, ctxUser)

	ctxUserToken := UseTokenCtx(ctx)
	assert.Empty(t, ctxUserToken)
}

// Exercise the real membership-backed cable authorization rather than reading
// repository-private context keys. Clearing a user must mask parent authority.
func TestSetUserCtxClearsInheritedCableActor(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			group, err := f.repos.Groups.GroupCreate(ctx, "Context fixture", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{
				Name: "Fixture owner", Email: "owner-context@example.invalid", DefaultGroupID: group.ID, IsOwner: true,
			})
			require.NoError(t, err)
			otherGroup, err := f.repos.Groups.GroupCreate(ctx, "Other context fixture", uuid.Nil)
			require.NoError(t, err)
			other, err := f.repos.Users.Create(ctx, repo.UserCreate{
				Name: "Other fixture owner", Email: "other-context@example.invalid", DefaultGroupID: otherGroup.ID, IsOwner: true,
			})
			require.NoError(t, err)
			for _, scope := range []string{repo.CableRead, repo.CableWrite} {
				owner.CredentialCableScope = scope
				parent := SetUserCtx(ctx, &owner, "synthetic session")
				require.NoError(t, f.repos.Groups.CableAccess(parent, group.ID, false))
				cleared := SetUserCtx(parent, nil, "")
				require.Nil(t, UseUserCtx(cleared))
				require.Empty(t, UseTokenCtx(cleared))
				require.ErrorIs(t, f.repos.Groups.CableAccess(cleared, group.ID, false), repo.ErrCableAccess)
				require.ErrorIs(t, f.repos.Groups.CableAccess(cleared, group.ID, true), repo.ErrCableAccess)
				require.NoError(t, f.repos.Groups.CableAccess(parent, group.ID, false))
				if scope == repo.CableWrite {
					require.NoError(t, f.repos.Groups.CableAccess(parent, group.ID, true))
				} else {
					require.ErrorIs(t, f.repos.Groups.CableAccess(parent, group.ID, true), repo.ErrCableAccess)
				}
				replaced := SetUserCtx(cleared, &other, "synthetic other session")
				require.NoError(t, f.repos.Groups.CableAccess(replaced, otherGroup.ID, true))
				require.ErrorIs(t, f.repos.Groups.CableAccess(replaced, group.ID, false), repo.ErrCableAccess)
			}
		})
	}
}

func TestSetUserCtx_SetsActor(t *testing.T) {
	uid := uuid.New()
	ctx := SetUserCtx(context.Background(), &repo.UserOut{ID: uid, Name: "Ada"}, "tok")
	assert.Equal(t, repo.Actor{Kind: repo.ActorUser, Origin: repo.OriginWeb, UserID: uid, Label: "Ada"}, repo.ActorFrom(ctx))

	key := repo.ActorFrom(SetAPIKeyAuth(ctx))
	assert.Equal(t, repo.Actor{Kind: repo.ActorAPIKey, Origin: repo.OriginAPI, UserID: uid, Label: "Ada"}, key)

	// A user loaded through a key is labelled with the key's name.
	named := SetAPIKeyAuth(SetUserCtx(context.Background(), &repo.UserOut{ID: uid, Name: "Ada", CredentialLabel: "Garage scanner"}, "tok"))
	assert.Equal(t, "Garage scanner", repo.ActorFrom(named).Label)
	assert.Equal(t, uid, repo.ActorFrom(named).UserID)

	workload := SetWorkloadIdentityAuth(SetUserCtx(context.Background(), &repo.UserOut{ID: uid, Name: "Ada", CredentialLabel: "CI"}, "tok"), uuid.New())
	assert.Equal(t, repo.ActorAPIKey, repo.ActorFrom(workload).Kind)
	assert.Equal(t, "CI", repo.ActorFrom(workload).Label)
}

func TestSetUserCtx_KeepsMCPOrigin(t *testing.T) {
	uid := uuid.New()
	ctx := SetUserCtx(repo.WithActorOrigin(context.Background(), repo.OriginMCP), &repo.UserOut{ID: uid, Name: "Ada", CredentialLabel: "Desk agent"}, "tok")
	assert.Equal(t, repo.Actor{Kind: repo.ActorUser, Origin: repo.OriginMCP, UserID: uid, Label: "Ada"}, repo.ActorFrom(ctx))
	assert.Equal(t, repo.Actor{Kind: repo.ActorAPIKey, Origin: repo.OriginMCP, UserID: uid, Label: "Desk agent"}, repo.ActorFrom(SetAPIKeyAuth(ctx)))
}

func TestSetUserCtx_NilResetsActorToSystem(t *testing.T) {
	ctx := SetUserCtx(context.Background(), &repo.UserOut{ID: uuid.New(), Name: "Ada"}, "tok")
	ctx = SetUserCtx(ctx, nil, "")
	assert.Equal(t, repo.Actor{Kind: repo.ActorSystem, Origin: repo.OriginSystem}, repo.ActorFrom(ctx))
}
