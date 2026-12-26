package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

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
