package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/skills"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	skillsList         = "skills/list"
	skillsGet          = "skills/get"
	skillRead          = "resources/read"
	skillURI           = "skill://homebox/inventory-search/SKILL.md"
	skillExtensionName = "io.modelcontextprotocol/skills"
)

// Exercise the stateless HTTP transport with the metadata and headers used by
// skill-aware clients, including the URI header required for resources/read.
func skillRPC(t *testing.T, r http.Handler, token, method, uri string) map[string]json.RawMessage {
	t.Helper()
	const version = "2026-07-28"
	params := map[string]any{"_meta": map[string]any{
		sdkmcp.MetaKeyProtocolVersion:    version,
		sdkmcp.MetaKeyClientInfo:         map[string]string{"name": "test", "version": "1"},
		sdkmcp.MetaKeyClientCapabilities: map[string]any{},
	}}
	if uri != "" {
		params["uri"] = uri
	}
	raw, err := json.Marshal(map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: method, mcpParamsKey: params})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", version)
	req.Header.Set("Mcp-Method", method)
	if method == skillRead {
		req.Header.Set("Mcp-Name", uri)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out struct{ Result map[string]json.RawMessage }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.NotNil(t, out.Result, rec.Body.String())
	require.JSONEq(t, `"complete"`, string(out.Result["resultType"]))
	require.JSONEq(t, `"private"`, string(out.Result["cacheScope"]))
	require.JSONEq(t, "0", string(out.Result["ttlMs"]))
	return out.Result
}

func TestMCPSkillDiscovery(t *testing.T) {
	_, r, _, token := newMCPTestRouter(t, func(c *config.Config) { c.MCP.Readonly = true; c.MCP.AppsEnabled = false })
	discover := skillRPC(t, r, token, "server/discover", "")
	var caps sdkmcp.ServerCapabilities
	require.NoError(t, json.Unmarshal(discover["capabilities"], &caps))
	require.Equal(t, map[string]any{}, caps.Extensions[skillExtensionName])
	require.NotNil(t, caps.Resources)
	require.NotNil(t, caps.Tools)
	require.Contains(t, string(discover["capabilities"]), `"logging"`)
	list := skillRPC(t, r, token, skillsList, "")
	require.NotContains(t, list, "nextCursor")
	var entries []skills.Skill
	require.NoError(t, json.Unmarshal(list["skills"], &entries))
	require.Len(t, entries, 10)
	expected, err := json.Marshal(skills.Catalog())
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(list["skills"]))
	listed := skillRPC(t, r, token, "resources/list", "")
	var resources []sdkmcp.Resource
	require.NoError(t, json.Unmarshal(listed["resources"], &resources))
	byURI := map[string]sdkmcp.Resource{}
	for _, file := range resources {
		byURI[file.URI] = file
	}
	for _, entry := range entries {
		require.Equal(t, entry.Frontmatter.Name, byURI[entry.URI].Name)
		require.Equal(t, entry.Frontmatter.Description, byURI[entry.URI].Description)
		one := skillRPC(t, r, token, skillsGet, entry.URI)
		want, err := json.Marshal(entry)
		require.NoError(t, err)
		require.JSONEq(t, string(want), string(one["skill"]))
		for _, file := range entry.Resources {
			read := skillRPC(t, r, token, skillRead, file.URI)
			var content []struct{ URI, MIMEType, Text string }
			require.NoError(t, json.Unmarshal(read["contents"], &content))
			require.Len(t, content, 1)
			require.Equal(t, file.URI, content[0].URI)
			require.Equal(t, "text/markdown", content[0].MIMEType)
			require.Len(t, content[0].Text, file.Size)
			require.Equal(t, file.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content[0].Text))))
		}
	}
}

func TestMCPSkillAccess(t *testing.T) {
	_, r, session, token := newMCPTestRouter(t)
	legacy := func(bearer, method string, params ...any) *httptest.ResponseRecorder {
		body := map[string]any{keyJSONRPC: "2.0", "id": 1, keyMethod: method}
		if len(params) > 0 {
			body[mcpParamsKey] = params[0]
		}
		return mcpPost(r, bearer, body)
	}
	require.Equal(t, http.StatusUnauthorized, legacy("", skillsList).Code)
	require.Contains(t, legacy(session, skillsList).Body.String(), skillURI)
	require.Contains(t, legacy(token, "resources/list").Body.String(), skillURI)
	require.Contains(t, legacy(token, skillRead, map[string]any{"uri": skillURI}).Body.String(), "text/markdown")
	invalid := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		var out struct{ Error struct{ Code int } }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.Equal(t, -32602, out.Error.Code, rec.Body.String())
	}
	invalid(legacy(token, skillsGet))
	invalid(legacy(token, skillsGet, nil))
	invalid(legacy(token, skillsGet, map[string]any{}))
	invalid(legacy(token, skillsList, map[string]any{"cursor": "bogus"}))
	for _, uri := range []any{"", 42, "skill://homebox/unknown/SKILL.md", "skill://homebox/inventory-search/references/conventions.md"} {
		invalid(legacy(token, skillsGet, map[string]any{"uri": uri}))
	}
	invalid(legacy(token, skillRead, map[string]any{"uri": "skill://homebox/inventory-search/../conventions.md"}))

	b := newMCPBrowser(t, r)
	read := b.tokens(b.consent(session)).AccessToken
	require.Contains(t, legacy(read, skillsList).Body.String(), skillURI)
	b = newMCPBrowser(t, r)
	account := b.tokens(b.consent(session, oauth.ScopeAccountRead)).AccessToken
	discover := skillRPC(t, r, account, "server/discover", "")
	require.NotContains(t, string(discover["capabilities"]), skillExtensionName)
	require.NotContains(t, legacy(account, "resources/list").Body.String(), "skill://")
	for _, method := range []string{skillsList, skillsGet} {
		res := legacy(account, method, map[string]any{"uri": skillURI})
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.Contains(t, res.Body.String(), "unsupported")
		require.NotContains(t, res.Body.String(), `"result"`)
	}
	invalid(legacy(account, skillRead, map[string]any{"uri": skillURI}))
}

func TestMCPSkillConcurrentReads(t *testing.T) {
	_, r, _, token := newMCPTestRouter(t)
	for i := range 6 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			skillRPC(t, r, token, skillsList, "")
			skillRPC(t, r, token, skillsGet, skillURI)
			skillRPC(t, r, token, skillRead, skillURI)
		})
	}
}
