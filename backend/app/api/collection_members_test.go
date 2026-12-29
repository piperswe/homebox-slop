package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestCollectionMemberListIncludesScopedRoles(t *testing.T) {
	a, router, tokens, _ := newFullPasskeyTestRouter(t, nil)
	ctx := t.Context()
	owner, err := a.services.User.GetSelf(ctx, tokens.Raw)
	require.NoError(t, err)
	require.NoError(t, a.db.UserGroup.Update().Where(usergroup.UserID(owner.ID), usergroup.GroupID(owner.DefaultGroupID)).
		SetRole(usergroup.RoleOwner).Exec(ctx))
	otherGroup, err := a.repos.Groups.GroupCreate(ctx, "Other collection", uuid.Nil)
	require.NoError(t, err)
	create := func(name, email string) repo.UserOut {
		t.Helper()
		out, err := a.repos.Users.Create(ctx, repo.UserCreate{Name: name, Email: email, DefaultGroupID: otherGroup.ID})
		require.NoError(t, err)
		return out
	}
	member := create("Member", "other-member@example.invalid")
	outside := create("Unrelated", "unrelated-member@example.invalid")
	require.NoError(t, a.db.UserGroup.Create().SetGroupID(owner.DefaultGroupID).SetUserID(member.ID).
		SetRole(usergroup.RoleUser).Exec(ctx))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/groups/members", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.Raw)
	req.Header.Set("X-Tenant", owner.DefaultGroupID.String())
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var members []map[string]any
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &members))
	require.ElementsMatch(t, []map[string]any{
		{"id": owner.ID.String(), "name": owner.Name, "email": owner.Email, "role": "owner"},
		{"id": member.ID.String(), "name": member.Name, "email": member.Email, "role": "user"},
	}, members)
	require.NotContains(t, res.Body.String(), outside.Email)
}
