package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

type delayedCaptureResponse struct {
	http.ResponseWriter
	extended chan<- time.Time
	delay    time.Duration
}

func (w delayedCaptureResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w delayedCaptureResponse) SetWriteDeadline(deadline time.Time) error {
	if err := http.NewResponseController(w.ResponseWriter).SetWriteDeadline(deadline); err != nil {
		return err
	}
	w.extended <- deadline
	// Keep the operation in flight beyond the server's original deadline.
	time.Sleep(w.delay)
	return nil
}

func TestGarageCaptureSlowRESTAndMCPResponses(t *testing.T) {
	owner := newContactOwner(t)
	enableTestGarage(t, owner)
	item := owner.create("items_create", map[string]any{"name": "Slow capture fixture"})
	src, err := owner.a.repos.Attachments.Create(t.Context(), item, repo.ItemCreateAttachment{
		Title: "slow-response.csv", Content: strings.NewReader("kind,date,title\nhistory,2024-02-03,Capture fixture\n"),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)
	selection := map[string]any{"attachmentId": src.ID}

	const shortWriteTimeout = 300 * time.Millisecond
	deadlines := make(chan time.Time, 2)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		owner.r.ServeHTTP(delayedCaptureResponse{ResponseWriter: w, extended: deadlines, delay: shortWriteTimeout + 50*time.Millisecond}, r)
	}))
	server.Config.WriteTimeout = shortWriteTimeout
	server.Start()
	t.Cleanup(server.Close)

	call := func(path string, body any, status int, response any) {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, bytes.NewReader(data))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+owner.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		started := time.Now()
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		require.Equal(t, status, res.StatusCode)
		require.NoError(t, json.NewDecoder(res.Body).Decode(response))
		select {
		case deadline := <-deadlines:
			require.Greater(t, deadline.Sub(started), shortWriteTimeout)
			require.Less(t, deadline.Sub(started), time.Minute)
		default:
			t.Fatal("capture used the server's original response deadline")
		}
	}

	var rest services.CaptureDraftView
	call("/api/v1/entities/"+item.String()+"/capture/csv", selection, http.StatusCreated, &rest)
	require.Len(t, rest.CSVRows, 1)
	selection["id"] = item
	var mcp struct {
		Result struct {
			IsError           bool                     `json:"isError"`
			StructuredContent repo.CaptureDraftSummary `json:"structuredContent"`
		} `json:"result"`
	}
	call("/mcp", map[string]any{
		keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/call",
		"params": map[string]any{"name": "vehicles_prepare_capture_csv", "arguments": selection},
	}, http.StatusOK, &mcp)
	require.False(t, mcp.Result.IsError)
	require.Equal(t, src.ID, mcp.Result.StructuredContent.AttachmentID)
	require.Equal(t, rest.ID, mcp.Result.StructuredContent.ID)
	require.Len(t, owner.a.db.CaptureDraft.Query().AllX(t.Context()), 1)
}

func TestGarageCaptureRESTAndMCPScope(t *testing.T) {
	const tool = "vehicles_prepare_capture_csv"
	owner := newContactOwner(t)
	enableTestGarage(t, owner)
	item := owner.create("items_create", map[string]any{"name": "Scoped capture fixture"})
	src, err := owner.a.repos.Attachments.Create(t.Context(), item, repo.ItemCreateAttachment{
		Title: "fixture.csv", Content: strings.NewReader("kind,date,title\nhistory,2024-02-03,Private draft title\n"),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)
	args := map[string]any{"id": item, "attachmentId": src.ID}
	b := newMCPBrowser(t, owner.r)
	reader := b.tokens(b.consent(owner.token, oauth.ScopeInventoryRead)).AccessToken
	_, refusal := owner.callRaw(reader, tool, args)
	require.Contains(t, refusal, "error")
	b = newMCPBrowser(t, owner.r)
	writer := b.tokens(b.consent(owner.token, oauth.ScopeInventoryWrite)).AccessToken
	raw, failure := owner.callAs(writer, tool, args)
	require.False(t, failure, raw)
	require.NotContains(t, raw, "Private draft title")
	var draft repo.CaptureDraftSummary
	require.NoError(t, json.Unmarshal([]byte(raw), &draft))

	codeArgs, err := json.Marshal(args)
	require.NoError(t, err)
	code := fmt.Sprintf("return call('%s', %s);", tool, codeArgs)
	raw, failure = owner.callAs(writer, garageCodeWrite, map[string]any{"code": code})
	require.False(t, failure, raw)
	require.NotContains(t, raw, "Private draft title")
	require.Contains(t, raw, draft.ID.String())
	require.Len(t, owner.a.db.CaptureDraft.Query().AllX(t.Context()), 1)
	path := "/entities/" + item.String() + "/capture/" + draft.ID.String()
	read := garageRequest(owner, owner.token, http.MethodGet, path, "application/json", nil)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	require.Equal(t, "private, no-store", read.Header().Get("Cache-Control"))
	require.Contains(t, read.Body.String(), "Private draft title")
	var view services.CaptureDraftView
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &view))
	require.Len(t, view.CSVRows, 1)

	other, err := owner.a.services.User.Login(t.Context(), mcpTestEmail, mcpTestPassword, false)
	require.NoError(t, err)
	denied := garageRequest(owner, other.Raw, http.MethodGet, path, "application/json", nil)
	require.Equal(t, http.StatusNotFound, denied.Code, denied.Body.String())
	require.NotContains(t, denied.Body.String(), "Private draft title")

	noConsent := garageRequest(owner, owner.token, http.MethodPost, strings.TrimSuffix(path, "/"+draft.ID.String()),
		"application/json", bytes.NewBufferString(`{"task":"invoice","consent":false}`))
	require.Equal(t, http.StatusConflict, noConsent.Code, noConsent.Body.String())
	require.Zero(t, owner.a.db.HistoricalEvent.Query().CountX(t.Context()))
}
