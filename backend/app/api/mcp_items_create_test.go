package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	type toolResponse struct {
		Error  json.RawMessage `json:"error"`
		Result struct {
			IsError bool           `json:"isError"`
			Item    repo.EntityOut `json:"structuredContent"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	decode := func(result response) toolResponse {
		t.Helper()
		var payload toolResponse
		require.Equal(t, http.StatusOK, result.status, result.body)
		require.NoError(t, json.Unmarshal([]byte(result.body), &payload))
		require.Empty(t, payload.Error, result.body)
		return payload
	}
	read := func(result response) repo.EntityOut {
		t.Helper()
		payload := decode(result)
		require.False(t, payload.Result.IsError, result.body)
		require.NotEqual(t, uuid.Nil, payload.Result.Item.ID, result.body)
		return payload.Result.Item
	}
	// A concurrent writer can outlast this fixture's 999ms SQLite busy
	// timeout on a loaded race-detector runner. The MCP contract allows a
	// bounded, structured busy response. Retry only that response, with
	// the same importRef and token, after the wave has drained. Every
	// logical create must still succeed and remain unique.
	readWithBusyRetry := func(result response, token, ref string) repo.EntityOut {
		t.Helper()
		const maxRetries = 3
		for attempt := 0; ; attempt++ {
			payload := decode(result)
			if !payload.Result.IsError {
				return read(result)
			}
			require.Less(t, attempt, maxRetries, "retry limit exceeded for %s: %s", ref, result.body)
			require.Len(t, payload.Result.Content, 1, result.body)
			require.Equal(t, "text", payload.Result.Content[0].Type)
			var structured struct {
				Code              string `json:"code"`
				RetryAfterSeconds int    `json:"retryAfterSeconds"`
			}
			require.NoError(t, json.Unmarshal([]byte(payload.Result.Content[0].Text), &structured))
			require.Equal(t, "busy", structured.Code, result.body)
			require.Equal(t, 1, structured.RetryAfterSeconds, result.body)
			time.Sleep(time.Duration(structured.RetryAfterSeconds) * time.Second)
			result = call(token, ref)
		}
	}
	tokenFor := func(i int) string {
		if i%2 == 0 {
			return session
		}
		return key
	}

	concurrent := func(refs []string) []response {
		results := make([]response, len(refs))
		start := make(chan struct{})
		var workers sync.WaitGroup
		for i, ref := range refs {
			workers.Go(func() {
				<-start
				results[i] = call(tokenFor(i), ref)
			})
		}
		close(start)
		workers.Wait()
		return results
	}
	assets := make(map[repo.AssetID]uuid.UUID)
	expectedItems := make(map[string]uuid.UUID)
	for wave := range 2 {
		refs := make([]string, 4)
		for i := range refs {
			refs[i] = fmt.Sprintf("wave-%d-photo-%d", wave, i)
		}
		for i, result := range concurrent(refs) {
			item := readWithBusyRetry(result, tokenFor(i), refs[i])
			expectedItems[refs[i]] = item.ID
			require.Positive(t, item.AssetID)
			require.NotContains(t, assets, item.AssetID)
			assets[item.AssetID] = item.ID
			require.Equal(t, refs[i], item.SerialNumber)
			require.Len(t, item.Fields, 1)
			require.Equal(t, "Photo", item.Fields[0].TextValue)
		}
	}
	results := concurrent([]string{"same-ref", "same-ref", "same-ref", "same-ref"})
	first := readWithBusyRetry(results[0], tokenFor(0), "same-ref")
	require.NotContains(t, assets, first.AssetID)
	require.Positive(t, first.AssetID)
	expectedItems["same-ref"] = first.ID
	for i, result := range results[1:] {
		require.Equal(t, first.ID, readWithBusyRetry(result, tokenFor(i+1), "same-ref").ID)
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
	retried := readWithBusyRetry(busy, session, "retry-ref")
	expectedItems["retry-ref"] = retried.ID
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
	recovered := read(call(session, "rollback-ref"))
	require.Equal(t, "rollback-ref", recovered.SerialNumber)
	expectedItems["rollback-ref"] = recovered.ID

	all, err := a.repos.Entities.GetAll(ctx, user.DefaultGroupID)
	require.NoError(t, err)
	seen := map[string]uuid.UUID{}
	for _, entity := range all {
		if !strings.HasPrefix(entity.Name, "Photo import ") {
			continue
		}
		expectedID, ok := expectedItems[entity.ImportRef]
		require.True(t, ok, "unexpected item after replay: %s (%s)", entity.Name, entity.ImportRef)
		require.NotContains(t, seen, entity.ImportRef, "duplicate item after replay")
		require.Equal(t, expectedID, entity.ID)
		seen[entity.ImportRef] = entity.ID
	}
	require.Equal(t, expectedItems, seen)
}
