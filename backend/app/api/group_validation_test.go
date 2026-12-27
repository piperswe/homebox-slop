package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestInvalidCollectionInvitationsAreBadRequests(t *testing.T) {
	o := newContactOwner(t)
	for _, fixture := range []struct {
		name   string
		uses   int
		expiry time.Time
	}{
		{"already member", 1, time.Now().Add(time.Hour)},
		{"expired", 1, time.Now().Add(-time.Hour)},
		{"used", 0, time.Now().Add(time.Hour)},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			token := hasher.GenerateToken()
			_, err := o.a.repos.Groups.InvitationCreate(context.Background(), o.gid, repo.GroupInvitationCreate{
				Token: token.Hash, Uses: fixture.uses, ExpiresAt: fixture.expiry,
			})
			require.NoError(t, err)
			rec := garageRequest(o, o.token, http.MethodPost, "/groups/invitations/"+token.Raw, "application/json", nil)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			saved, err := o.a.repos.Groups.InvitationGet(context.Background(), token.Hash)
			require.NoError(t, err)
			require.Equal(t, fixture.uses, saved.Uses)
		})
	}
	rec := garageRequest(o, o.token, http.MethodPost, "/groups/invitations/invalid-token", "application/json", nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestInvalidCollectionSettingsAreBadRequests(t *testing.T) {
	o := newContactOwner(t)
	for _, fixture := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/groups", `{"name":""}`},
		{http.MethodPost, "/groups", `{"name":"  "}`},
		{http.MethodPut, "/groups", `{"name":"","currency":"USD"}`},
		{http.MethodPut, "/groups", `{"name":"Home","currency":""}`},
		{http.MethodPut, "/groups", `{"name":"Home","currency":"INVALID"}`},
		{http.MethodDelete, "/groups/members/"+uuid.Nil.String(), ""},
	} {
		rec := garageRequest(o, o.token, fixture.method, fixture.path, "application/json", strings.NewReader(fixture.body))
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
}
