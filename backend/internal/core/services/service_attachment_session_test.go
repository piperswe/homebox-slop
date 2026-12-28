package services

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestAttachmentCredentialsFollowSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "attachment-session-password")
	first, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)
	second, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)

	checkRoles := func(token string, expected authroles.Role) {
		t.Helper()
		roles, err := tRepos.AuthTokens.GetRoles(ctx, token)
		require.NoError(t, err)
		require.Equal(t, []string{expected.String()}, roles.Slice())
	}
	checkRoles(first.Raw, authroles.RoleUser)
	checkRoles(first.AttachmentToken, authroles.RoleAttachments)

	_, err = tSvc.User.GetSelf(ctx, first.AttachmentToken)
	require.NoError(t, err)
	require.NoError(t, tSvc.User.Logout(ctx, first.Raw))
	_, err = tSvc.User.GetSelf(ctx, first.AttachmentToken)
	require.Error(t, err)
	_, err = tSvc.User.GetSelf(ctx, second.AttachmentToken)
	require.NoError(t, err, "another device's attachment credential survives logout")

	renewed, err := tSvc.User.RenewToken(ctx, second.Raw)
	require.NoError(t, err)
	checkRoles(renewed.Raw, authroles.RoleUser)
	checkRoles(renewed.AttachmentToken, authroles.RoleAttachments)
	_, err = tSvc.User.GetSelf(ctx, second.AttachmentToken)
	require.Error(t, err)
	_, err = tSvc.User.GetSelf(ctx, renewed.AttachmentToken)
	require.NoError(t, err)

	// Even if a parent session disappears without going through Logout, the
	// persisted child token is unable to authenticate on its own.
	require.NoError(t, tRepos.AuthTokens.DeleteToken(ctx, hasher.HashToken(renewed.Raw)))
	_, err = tSvc.User.GetSelf(ctx, renewed.AttachmentToken)
	require.Error(t, err)
}

func TestPasswordChangeRetainsOnlyCurrentAttachmentCredential(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "current-attachment-password")
	current, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)
	other, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)
	reqCtx := SetUserCtx(ctx, &usr, current.Raw)
	svcCtx := Context{Context: reqCtx, UID: usr.ID, GID: usr.DefaultGroupID, User: &usr}
	require.True(t, tSvc.User.ChangePassword(svcCtx, "current-attachment-password", "updated-attachment-password"))
	_, err = tSvc.User.GetSelf(ctx, current.AttachmentToken)
	require.NoError(t, err)
	_, err = tSvc.User.GetSelf(ctx, other.AttachmentToken)
	require.Error(t, err)
}

func TestConcurrentSessionRenewalOnlyOnePairSurvives(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "concurrent-renewal-password")
	first, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)

	var success atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 2 {
		wg.Go(func() {
			<-start
			if _, err := tSvc.User.RenewToken(ctx, first.Raw); err == nil {
				success.Add(1)
			}
		})
	}
	close(start)
	wg.Wait()
	require.Equal(t, int32(1), success.Load())
	_, err = tSvc.User.GetSelf(ctx, first.AttachmentToken)
	require.Error(t, err)
	require.Equal(t, 1, countUserSessions(t, ctx, usr.ID))
}

func TestFullSessionUserRequiresLiveUserRole(t *testing.T) {
	ctx := context.Background()
	usr := newTestUserWithPassword(t, "full-session-role-password")
	pair, err := tSvc.User.createSessionToken(ctx, usr.ID, false)
	require.NoError(t, err)
	owner, err := tSvc.User.GetFullSessionUser(ctx, pair.Raw)
	require.NoError(t, err)
	require.Equal(t, usr.ID, owner.ID)
	_, err = tSvc.User.GetSelf(ctx, pair.AttachmentToken)
	require.NoError(t, err, "limited attachment access remains valid")
	_, err = tSvc.User.GetFullSessionUser(ctx, pair.AttachmentToken)
	require.True(t, ent.IsNotFound(err))

	for _, tc := range []struct {
		name    string
		roles   []authroles.Role
		expires time.Time
	}{
		{"legacy attachment scope", []authroles.Role{authroles.RoleAttachments}, time.Now().Add(time.Hour)},
		{"no roles", nil, time.Now().Add(time.Hour)},
		{"expired user role", []authroles.Role{authroles.RoleUser}, time.Now().Add(-time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := hasher.GenerateToken()
			_, err := tRepos.AuthTokens.CreateToken(ctx, repo.UserAuthTokenCreate{UserID: usr.ID, TokenHash: token.Hash, ExpiresAt: tc.expires}, tc.roles...)
			require.NoError(t, err)
			_, err = tSvc.User.GetFullSessionUser(ctx, token.Raw)
			require.True(t, ent.IsNotFound(err))
		})
	}
	require.NoError(t, tSvc.User.Logout(ctx, pair.Raw))
	_, err = tSvc.User.GetFullSessionUser(ctx, pair.Raw)
	require.True(t, ent.IsNotFound(err))
}
