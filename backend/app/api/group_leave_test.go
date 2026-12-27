package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCollectionMembersCanLeaveThemselvesButNotOtherMembers(t *testing.T) {
	o := newContactOwner(t)
	memberID, memberToken := o.member("leaving@example.test")
	otherID, _ := o.member("remaining@example.test")
	ctx := context.Background()

	// A non-owner cannot remove another member.
	rec := garageRequest(o, memberToken, http.MethodDelete, "/groups/members/"+otherID.String(), "", nil)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	// The only owner cannot leave a collection with members.
	rec = garageRequest(o, o.token, http.MethodDelete, "/groups/members/"+o.uid.String(), "", nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = garageRequest(o, memberToken, http.MethodDelete, "/groups/members/"+memberID.String(), "", nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	member, err := o.a.repos.Users.GetOneID(ctx, memberID)
	require.NoError(t, err)
	require.NotEqual(t, o.gid, member.DefaultGroupID)
	require.NotContains(t, member.GroupIDs, o.gid)
	require.Contains(t, member.GroupIDs, member.DefaultGroupID)

	// A stale active-tenant header is denied; the default now points to a
	// valid collection and can be discovered without the old tenant header.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/groups", nil)
	req.Header.Set("Authorization", "Bearer "+memberToken)
	req.Header.Set("X-Tenant", o.gid.String())
	rec = httptest.NewRecorder()
	o.r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	rec = garageRequest(o, memberToken, http.MethodGet, "/groups", "", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), member.DefaultGroupID.String())
}
