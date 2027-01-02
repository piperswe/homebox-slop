package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestCableRESTAccess(t *testing.T) {
	const inputKey = "input"
	o := newContactOwner(t)
	item := o.create("items_create", map[string]any{"name": "Cable fixture", testEnergyQuantity: 1})
	call := func(token, method, path string, in any) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(in)
		require.NoError(t, err)
		r := httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Tenant", o.gid.String())
		w := httptest.NewRecorder()
		o.r.ServeHTTP(w, r)
		return w
	}
	path := "entities/" + item.String() + "/cable-profile"
	require.Equal(t, http.StatusForbidden, call(o.token, http.MethodGet, "cable-definitions", nil).Code)
	enabled := true
	settings := repo.GroupUpdate{Name: "Test collection", Currency: "USD", CablesEnabled: &enabled}
	result := call(o.token, http.MethodPut, "groups", settings)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	body := repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthEvidence: cables.Unknown}}
	result = call(o.token, http.MethodPut, path, body)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	body.RequestKey = uuid.NewString()
	require.Equal(t, http.StatusConflict, call(o.token, http.MethodPut, path, body).Code)
	key, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "Restricted"})
	require.NoError(t, err)
	for _, endpoint := range []string{path, "cable-definitions", "group/exports"} {
		require.Equal(t, http.StatusForbidden, call(key.Token, http.MethodGet, endpoint, nil).Code, endpoint)
	}
	for _, endpoint := range []string{"users/self/api-keys", "users/self/federated-credentials", "group/exports"} {
		require.Equal(t, http.StatusForbidden, call(key.Token, http.MethodPost, endpoint, nil).Code, endpoint)
	}
	reader, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "Read cable profiles", CableScope: repo.CableRead})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, call(reader.Token, http.MethodGet, path, nil).Code)
	require.Equal(t, http.StatusForbidden, call(reader.Token, http.MethodPut, path, body).Code)
	history := "entities/" + item.String() + "/cable-tests"
	require.Equal(t, http.StatusForbidden, call(key.Token, http.MethodGet, history, nil).Code)
	require.Equal(t, http.StatusOK, call(reader.Token, http.MethodGet, history, nil).Code)
	gauge, missing := int64(16), uuid.New()
	in := repo.CableTestInput{TestContext: repo.TestContext{Method: "Documented claim"}, RequestKey: uuid.NewString(), ExpectedRevision: 1, ObservedAt: time.Now().UTC(), Measurements: []cables.Observation{{Property: "wire.gauge", Source: "marking", Status: "supported", Unit: "AWG", NumberValue: &gauge, Outcome: "not_attempted"}}}
	require.Equal(t, http.StatusForbidden, call(reader.Token, http.MethodPost, history, in).Code)
	require.Equal(t, http.StatusForbidden, call(key.Token, http.MethodPost, history, in).Code)
	in.AttachmentID = &missing
	require.Equal(t, http.StatusNotFound, call(o.token, http.MethodPost, history, in).Code)
	in.AttachmentID = nil
	result = call(o.token, http.MethodPost, history, in)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())

	// The recorded test keeps the connectors as they are. Both interfaces say so.
	rewire := repo.CableSave{RequestKey: uuid.NewString(), ExpectedRevision: 2, Profile: cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown, Endpoints: []cables.Endpoint{
		{ID: uuid.New(), Label: "A", Connector: "usb.c", Termination: "plug", Role: "unknown"},
		{ID: uuid.New(), Label: "B", Connector: "usb.c", Termination: "plug", Role: "unknown"},
	}}}
	result = call(o.token, http.MethodPut, path, rewire)
	require.Equal(t, http.StatusConflict, result.Code, result.Body.String())
	require.JSONEq(t, `{"code":"cable_has_tests","error":"this cable has recorded tests, so its connectors, configurations and paths cannot change"}`, result.Body.String())
	refused := map[string]any{"id": item.String(), inputKey: rewire, "dryRun": false}
	o.fails("cables_profile_save", refused, "cable_has_tests")
	o.fails("cables_profile_save", refused, "this cable has recorded tests")

	args := map[string]any{"id": item.String()}
	text, failed := o.callAs(key.Token, "cables_get", args)
	require.True(t, failed, text)
	require.NotContains(t, text, "wire.gauge")
	text, failed = o.callAs(reader.Token, "cables_export", args)
	require.False(t, failed, text)
	require.Contains(t, text, "wire.gauge")
	require.Contains(t, o.ok("cables_query", map[string]any{inputKey: map[string]any{"kind": cables.Spool, "stock": true}}), item.String())
	newItem := o.create("items_create", map[string]any{
		"name": "Spare reel", testEnergyQuantity: 1,
		"fields": []map[string]string{{"type": "text", "name": "Source", "textValue": "Workshop"}},
	})
	o.ok("attachments_upload", map[string]any{
		testKeyItemID: newItem, testKeyFilename: "manual.pdf",
		testKeyContentBase64: base64.StdEncoding.EncodeToString(makeTestPDF("manual")),
	})
	input := map[string]any{testServiceRequestKey: uuid.NewString(), testEnergyExpectedRevision: 0, "profile": map[string]any{"kind": cables.Spool, "lengthEvidence": cables.Unknown}}
	command := map[string]any{"id": newItem.String(), inputKey: input, "dryRun": true}
	require.Contains(t, o.ok("cables_profile_save", command), newItem.String())
	newPath := "entities/" + newItem.String() + "/cable-profile"
	require.Equal(t, http.StatusNotFound, call(o.token, http.MethodGet, newPath, nil).Code)
	command["dryRun"] = false
	text, failed = o.callAs(reader.Token, "cables_profile_save", command)
	require.True(t, failed, text)
	require.Equal(t, http.StatusNotFound, call(o.token, http.MethodGet, newPath, nil).Code)
	require.Contains(t, o.ok("cables_profile_save", command), newItem.String())
	require.Equal(t, http.StatusOK, call(reader.Token, http.MethodGet, newPath, nil).Code)

	const remove = "cables_profile_delete"
	deletion := repo.CableProfileDelete{RequestKey: uuid.NewString(), ExpectedRevision: 2}
	command[inputKey] = deletion
	command["id"] = item.String()
	o.fails(remove, command, "cable_has_tests")
	command["id"] = newItem.String()
	o.fails(remove, command, "conflict")
	deletion.ExpectedRevision = 1
	command[inputKey] = deletion
	text, failed = o.callAs(reader.Token, remove, command)
	require.True(t, failed, text)
	command["dryRun"] = true
	require.Contains(t, o.ok(remove, command), newItem.String())
	require.Equal(t, http.StatusOK, call(o.token, http.MethodGet, newPath, nil).Code)
	original := call(o.token, http.MethodGet, "entities/"+newItem.String(), nil)
	require.Equal(t, http.StatusOK, original.Code)
	require.Contains(t, original.Body.String(), "Workshop")
	require.Contains(t, original.Body.String(), "manual.pdf")
	command["dryRun"] = false
	require.Contains(t, o.ok(remove, command), newItem.String())
	require.Contains(t, o.ok(remove, command), newItem.String())
	require.Equal(t, http.StatusNotFound, call(o.token, http.MethodGet, newPath, nil).Code)
	require.NotContains(t, o.ok("cables_query", map[string]any{inputKey: map[string]any{"kind": cables.Spool}}), newItem.String())
	after := call(o.token, http.MethodGet, "entities/"+newItem.String(), nil)
	require.Equal(t, http.StatusOK, after.Code)
	require.Contains(t, after.Body.String(), "Workshop")
	require.Contains(t, after.Body.String(), "manual.pdf")
}
