package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

func TestGarageIssuesRESTAndScopedMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Garage issue fixture without a profile"})
	path := "/api/v1/entities/" + item.String() + "/issues"
	do := func(method, url string, body any, tenant uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, url, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		out := httptest.NewRecorder()
		o.r.ServeHTTP(out, req)
		return out
	}
	issue := do(http.MethodPost, path, map[string]any{serviceTestTitleKey: "Intermittent radio failure", "severity": "low", testServiceRequestKey: "new-issue"}, o.gid)
	require.Equal(t, http.StatusCreated, issue.Code, issue.Body.String())
	var created services.IssueWriteResult
	require.NoError(t, json.Unmarshal(issue.Body.Bytes(), &created))
	uri := path + "/" + created.ID.String()
	observation := do(http.MethodPost, uri+"/observations", map[string]any{
		"date": "2025-07-01", "source": "Owner", "privateNotes": "private-observation-for-owner", testServiceRequestKey: "observe",
	}, o.gid)
	require.Equal(t, http.StatusCreated, observation.Code, observation.Body.String())
	detail := do(http.MethodGet, uri, nil, o.gid)
	require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
	require.Equal(t, "private, no-store", detail.Header().Get("Cache-Control"))
	require.Contains(t, detail.Body.String(), "private-observation-for-owner")
	report := do(http.MethodGet, uri+"/customer-history", nil, o.gid)
	require.Equal(t, http.StatusOK, report.Code, report.Body.String())
	require.NotContains(t, report.Body.String(), "private-observation-for-owner")

	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other issue collection", o.uid)
	require.NoError(t, err)
	denied := do(http.MethodGet, uri, nil, other.ID)
	require.Equal(t, http.StatusNotFound, denied.Code, denied.Body.String())
	list := do(http.MethodGet, path+"?open=true", nil, o.gid)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	const readTool = "vehicles_open_issues"
	const writeTool = "vehicles_issue_save"
	args := map[string]any{"id": item}
	require.JSONEq(t, list.Body.String(), o.ok(readTool, args))
	code := fmt.Sprintf("return call('%s', {id: '%s'});", readTool, item)
	require.Contains(t, o.ok("codemode_read", map[string]any{"code": code}), "Intermittent radio failure")
	b := newMCPBrowser(t, o.r)
	reader := b.tokens(b.consent(o.token, oauth.ScopeInventoryRead)).AccessToken
	const title = "Draft from delegated client"
	_, blocked := o.callRaw(reader, writeTool, map[string]any{"id": item, "settings": map[string]any{
		serviceTestTitleKey: title, "severity": "low", testServiceRequestKey: "blocked-test",
	}})
	require.Contains(t, blocked, "error")
	read, failed := o.callAs(reader, readTool, args)
	require.False(t, failed, read)
	require.NotContains(t, read, title)
}
