package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

func TestAIAdministrationOwner(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	o.a.services.AI = ai.NewRuntime(ai.NewStore(o.a.db.Sql(), ai.Policy{Enabled: true}), embed.NewInferenceLimits(2))
	_, member := o.member("ai-member@example.test")
	key, err := o.a.services.User.CreateAPIKey(t.Context(), o.uid, repo.APIKeyCreate{Name: "AI admin denial"})
	require.NoError(t, err)
	const path = "/api/v1/groups/ai"
	for _, token := range []string{member, key.Token} {
		require.Equal(t, 403, f.request(http.MethodGet, path+"/providers", token, o.gid.String(), nil).Code)
		require.Equal(t, 403, f.request(http.MethodPost, path+"/apply", token, o.gid.String(), ai.Approval{}).Code)
	}
	res := f.request(http.MethodGet, path+"/providers", o.token, o.gid.String(), nil)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	req := httptest.NewRequest(http.MethodPut, path+"/draft", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("X-Tenant", o.gid.String())
	req.Header.Set("Origin", "https://unrelated.invalid")
	req.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	o.r.ServeHTTP(denied, req)
	require.Equal(t, 403, denied.Code)
}
