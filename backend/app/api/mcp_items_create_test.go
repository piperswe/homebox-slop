package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestMCPConcurrentItemCreates(t *testing.T) {
	a, tokens := newAuthTestAppWithSQLite(t, "file:"+filepath.Join(t.TempDir(), "inventory.db")+
		"?_pragma=busy_timeout=999&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite")
	_, router, session, key := configureMCPTestRouter(t, a, tokens)
	type response struct {
		status int
		body   string
	}
	call := func(token, ref string) response {
		rec := mcpPost(router, token, map[string]any{
			keyJSONRPC: "2.0", "id": 1, keyMethod: mcpToolsCall,
			mcpParamsKey: map[string]any{"name": "items_create", mcpArgumentsKey: map[string]any{
				"name": "Photo import " + ref, "importRef": ref, "serialNumber": ref,
				"fields": []map[string]string{{"type": "text", "name": "Source", "textValue": "Photo"}},
			}},
		})
		return response{status: rec.Code, body: rec.Body.String()}
	}
	read := func(result response) repo.EntityOut {
		t.Helper()
		var payload struct {
			Error  json.RawMessage `json:"error"`
			Result struct {
				IsError bool           `json:"isError"`
				Item    repo.EntityOut `json:"structuredContent"`
			} `json:"result"`
		}
		require.Equal(t, http.StatusOK, result.status, result.body)
		require.NoError(t, json.Unmarshal([]byte(result.body), &payload))
		require.Empty(t, payload.Error, result.body)
		require.False(t, payload.Result.IsError, result.body)
		require.NotEqual(t, uuid.Nil, payload.Result.Item.ID, result.body)
		return payload.Result.Item
	}
	concurrent := func(refs []string) []response {
		results := make([]response, len(refs))
		start := make(chan struct{})
		var workers sync.WaitGroup
		for i, ref := range refs {
			workers.Go(func() {
				<-start
				token := session
				if i%2 != 0 {
					token = key
				}
				results[i] = call(token, ref)
			})
		}
		close(start)
		workers.Wait()
		return results
	}
	assets := make(map[repo.AssetID]uuid.UUID)
	for wave := range 2 {
		refs := make([]string, 4)
		for i := range refs {
			refs[i] = fmt.Sprintf("wave-%d-photo-%d", wave, i)
		}
		for i, result := range concurrent(refs) {
			item := read(result)
			require.Positive(t, item.AssetID)
			require.NotContains(t, assets, item.AssetID)
			assets[item.AssetID] = item.ID
			require.Equal(t, refs[i], item.SerialNumber)
			require.Len(t, item.Fields, 1)
			require.Equal(t, "Photo", item.Fields[0].TextValue)
		}
	}
	results := concurrent([]string{"same-ref", "same-ref", "same-ref", "same-ref"})
	first := read(results[0])
	for _, result := range results[1:] {
		require.Equal(t, first.ID, read(result).ID)
	}
	user, err := a.services.User.GetSelf(context.Background(), session)
	require.NoError(t, err)
	item, err := a.repos.Entities.GetByRef(context.Background(), user.DefaultGroupID, "same-ref")
	require.NoError(t, err)
	require.Equal(t, first.ID, item.ID)

	ctx := context.Background()
	tx, err := a.db.Tx(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	require.NoError(t, tx.Exec(ctx, "UPDATE groups SET garage_enabled = garage_enabled WHERE 0"))
	busy := call(session, "retry-ref")
	require.Equal(t, http.StatusOK, busy.status, busy.body)
	require.Contains(t, busy.body, `"isError":true`)
	require.Contains(t, busy.body, `\"code\":\"busy\"`)
	require.Contains(t, busy.body, `\"retryAfterSeconds\":1`)
	require.NoError(t, tx.Rollback())
	retried := read(call(session, "retry-ref"))
	require.Equal(t, retried.ID, read(call(session, "retry-ref")).ID)

	_, err = a.db.Sql().ExecContext(ctx, `CREATE TRIGGER reject_test_serial BEFORE UPDATE ON entities
		WHEN NEW.serial_number = 'rollback-ref' BEGIN SELECT RAISE(ABORT, 'test update failed'); END`)
	require.NoError(t, err)
	failed := call(session, "rollback-ref")
	require.Equal(t, http.StatusOK, failed.status, failed.body)
	require.Contains(t, failed.body, "test update failed")
	exists, err := a.repos.Entities.CheckRef(ctx, user.DefaultGroupID, "rollback-ref")
	require.NoError(t, err)
	require.False(t, exists)
	_, err = a.db.Sql().ExecContext(ctx, "DROP TRIGGER reject_test_serial")
	require.NoError(t, err)
	require.Equal(t, "rollback-ref", read(call(session, "rollback-ref")).SerialNumber)
}
