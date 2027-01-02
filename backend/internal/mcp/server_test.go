package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

const testSchemaTypeObject = "object"

// The SDK runs handlers in its own goroutines, so an unrecovered panic would
// take down the whole server.
func TestToolHandlerRecoversPanics(t *testing.T) {
	handler := toolHandler(nil, tools.ToolDef{
		Name:        "test_panics",
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			panic("secret internal detail")
		},
	})
	res, err := handler(context.Background(), &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	require.True(t, res.IsError)
	text := res.Content[0].(*sdkmcp.TextContent).Text
	assert.Contains(t, text, "internal error")
	assert.NotContains(t, text, "secret")
}

// Every tool's schema must resolve, or the tool would reject all calls.
func TestAllToolSchemasResolve(t *testing.T) {
	for _, tool := range tools.AllTools(&tools.Env{}) {
		_, err := schemaFor(tool)
		assert.NoError(t, err, tool.Name)
	}
}

func TestOAuthToolScopes(t *testing.T) {
	active := tools.ActiveTools(&tools.Env{})
	names := func(scopes ...string) map[string]bool {
		out := make(map[string]bool)
		for _, tool := range oauthTools(active, scopes) {
			out[tool.Name] = true
		}
		return out
	}

	read := names(oauth.ScopeInventoryRead)
	assert.True(t, read["items_list"])
	assert.False(t, read["items_create"])
	assert.False(t, read["users_self_get"])
	assert.False(t, read["users_self_delete"])

	write := names(oauth.ScopeInventoryWrite)
	assert.True(t, write["items_list"])
	assert.True(t, write["items_create"])
	assert.False(t, write["items_delete"])

	inventoryDelete := names(oauth.ScopeInventoryDelete)
	assert.True(t, inventoryDelete["items_list"])
	assert.True(t, inventoryDelete["items_create"])
	assert.True(t, inventoryDelete["items_delete"])
	assert.False(t, inventoryDelete["group_delete"])

	account := names(oauth.ScopeAccountWrite)
	assert.True(t, account["users_self_get"])
	assert.True(t, account["users_self_update"])
	assert.True(t, account["users_change_password"])
	assert.False(t, account["users_self_delete"])
	assert.False(t, account["items_list"])

	groups := names(oauth.ScopeGroupsDelete)
	assert.True(t, groups["group_get"])
	assert.True(t, groups["group_update"])
	assert.True(t, groups["group_delete"])
	assert.False(t, groups["users_self_delete"])

	notifiers := names(oauth.ScopeNotifiersDelete)
	assert.True(t, notifiers["notifiers_list"])
	assert.True(t, notifiers["notifiers_create"])
	assert.True(t, notifiers["notifiers_delete"])
	assert.False(t, notifiers["users_self_delete"])

	for _, tool := range []string{"attachment_categories_list", "attachment_categories_get", "attachment_categories_suggest", "attachments_search", "attachments_list", "attachments_get"} {
		assert.True(t, read[tool], tool)
	}
	assert.False(t, read["attachments_upload"])
	assert.False(t, read["attachment_preferences_get"])
	assert.False(t, write["attachments_replace"])
	assert.True(t, inventoryDelete["attachments_replace"])
	assert.True(t, account["attachment_preferences_get"])
	assert.True(t, account["attachment_preferences_reset"])
	assert.False(t, account["attachment_categories_create"])
	assert.True(t, groups["attachment_categories_create"])
	assert.True(t, groups["attachment_categories_archive"])
	assert.False(t, groups["attachment_preferences_set"])

	allDelegated := names(oauth.SupportedScopes()...)
	assert.False(t, allDelegated["users_self_delete"])

	for _, tool := range active {
		required := requiredOAuthScope(tool)
		if tool.Name == "users_self_delete" {
			assert.Empty(t, required)
			continue
		}
		assert.NotEmpty(t, required, tool.Name)
	}
}

func TestToolHandlerEnforcesOAuthScope(t *testing.T) {
	called := false
	accountDelete := toolHandler(nil, tools.ToolDef{
		Name:        "users_self_delete",
		Write:       true,
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			called = true
			return map[string]any{"deleted": true}, nil
		},
	})
	ctx := oauth.WithGrantScopes(context.Background(), []string{oauth.ScopeAccountWrite})
	res, err := accountDelete(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.False(t, called)

	inventoryRead := toolHandler(nil, tools.ToolDef{
		Name:        "items_list",
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			called = true
			return map[string]any{"items": []any{}}, nil
		},
	})
	called = false
	res, err = inventoryRead(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.False(t, called)

	ctx = oauth.WithGrantScopes(context.Background(), []string{oauth.ScopeInventoryRead})
	res, err = inventoryRead(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	assert.True(t, called)
}

func TestMCPTokenVerifierContention(t *testing.T) {
	handler := BuildHTTPHandler(ServerOptions{TokenVerifier: func(context.Context, string) (*AuthResult, error) {
		return nil, &pgconn.PgError{Code: "40001"}
	}})
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer session")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "1", rec.Header().Get("Retry-After"))
	require.Contains(t, rec.Body.String(), `"code":"busy"`)
}

func TestCableCodemodePermissions(t *testing.T) {
	all := tools.ActiveTools(&tools.Env{})
	read := buildCodemodeRegistry(all, false)
	write := buildCodemodeRegistry(all, true)
	for _, name := range []string{"cables_query", "cables_tests_list", "wire_stock_get", "cables_find_compatible"} {
		assert.Contains(t, read.byName, name)
		assert.Equal(t, oauth.ScopeInventoryRead, requiredOAuthScope(read.byName[name]))
	}
	for _, name := range []string{"cables_profile_save", "cables_test_record", "wire_stock_cut", "cable_connections_record"} {
		assert.NotContains(t, read.byName, name)
		assert.Contains(t, write.byName, name)
		assert.Equal(t, oauth.ScopeInventoryWrite, requiredOAuthScope(write.byName[name]))
	}
	assert.NotContains(t, read.byName, "cables_profile_delete")
	assert.Contains(t, write.byName, "cables_profile_delete")
	assert.Equal(t, oauth.ScopeInventoryDelete, requiredOAuthScope(write.byName["cables_profile_delete"]))
	assert.Equal(t, oauth.ScopeInventoryDelete, requiredOAuthScope(write.byName["cable_ports_delete"]))
}

func TestEnrichmentReadScope(t *testing.T) {
	ctx := oauth.WithGrantScopes(t.Context(), []string{oauth.ScopeInventoryRead})
	found := map[string]bool{}
	for _, tool := range tools.AllTools(&tools.Env{}) {
		switch tool.Name {
		case "enrichment_start", "enrichment_question_answer", "enrichment_run_undo":
			found[tool.Name] = true
			require.Equal(t, oauth.ScopeInventoryWrite, requiredOAuthScope(tool))
			result, err := toolHandler(nil, tool)(ctx, nil)
			require.NoError(t, err)
			require.True(t, result.IsError)
			require.Contains(t, result.Content[0].(*sdkmcp.TextContent).Text, "insufficient_scope")
		}
	}
	require.Len(t, found, 3)
}
