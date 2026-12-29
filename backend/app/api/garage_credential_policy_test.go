package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestGaragePrivateAccessMatchesRESTAndMCP(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Private ownership fixture"})
	path := "/entities/" + item.String() + "/garage-ownership"
	ctx := t.Context()
	cred, err := o.a.repos.FederatedCreds.Create(ctx, o.uid, repo.FederatedCredentialCreate{
		Name: "Fixture automation", Issuer: "https://issuer.example", Subject: "fixture", Audience: testWorkloadAudience,
	})
	require.NoError(t, err)
	federated := hasher.GenerateFederatedTokenCtx(ctx)
	require.NoError(t, o.a.repos.FederatedCreds.CreateToken(ctx, cred.ID, federated.Hash, time.Now().Add(time.Hour)))
	apiKey, err := o.a.services.User.CreateAPIKey(ctx, o.uid, repo.APIKeyCreate{Name: "Ordinary user credential"})
	require.NoError(t, err)

	for _, bearer := range []string{o.token, apiKey.Token} {
		response := garageRequest(o, bearer, http.MethodGet, path, "application/json", nil)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		_, failed := o.callAs(bearer, "vehicles_ownership_get", map[string]any{"id": item})
		require.False(t, failed)
	}

	draftResponse := garageRequest(o, o.token, http.MethodGet, "/entities/"+item.String()+"/detail-edit", "application/json", nil)
	require.Equal(t, http.StatusOK, draftResponse.Code)
	var draft repo.DetailDraft
	require.NoError(t, json.Unmarshal(draftResponse.Body.Bytes(), &draft))
	serialChange := `{"requestKey":"workload-serial","changeSerial":true,"fieldToken":"` + draft.FieldToken + `","item":{"name":"Test","quantity":1,"serialNumber":"PRIVATE"}}`
	const privatePlate = `{"requestKey":"private-plate","jurisdiction":"TX","plate":"TEST-PLATE","effectiveOn":"2025-01-01"}`
	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/entities/" + item.String() + "/detail-edit", serialChange},
		{http.MethodGet, path, ""},
		{http.MethodGet, path + "/documents", ""},
		{http.MethodGet, "/entities/" + item.String() + "/detail-context/activity", ""},
		{http.MethodGet, "/entities/" + item.String() + "/detail-context/references?attachmentId=" + item.String(), ""},
		{http.MethodPost, path + "/plates", privatePlate},
	} {
		response := garageRequest(o, federated.Raw, request.method, request.path, "application/json", strings.NewReader(request.body))
		require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"vehicles_ownership_get", map[string]any{"id": item}},
		{"vehicles_documents_list", map[string]any{"id": item}},
		{"vehicles_plate_save", map[string]any{"id": item, testScheduleSettings: map[string]any{
			testServiceRequestKey: "private-plate", testEnergyExpectedRevision: 0, "jurisdiction": "TX", "plate": "TEST-PLATE", "effectiveOn": "2025-01-01",
		}}},
	} {
		text, failed := o.callAs(federated.Raw, tc.name, tc.args)
		require.True(t, failed, tc.name)
		require.Contains(t, text, "workload identity")
	}
	private := o.ok("vehicles_ownership_get", map[string]any{"id": item})
	require.NotContains(t, private, "TEST-PLATE", "rejected writes must not change private records")

	// The item page's record hints must not reveal that private records exist.
	saved := garageRequest(o, o.token, http.MethodPost, path+"/plates", "application/json", strings.NewReader(privatePlate))
	require.Less(t, saved.Code, 300, saved.Body.String())
	for bearer, visible := range map[string]bool{o.token: true, federated.Raw: false} {
		response := garageRequest(o, bearer, http.MethodGet, "/entities/"+item.String()+"/detail-context", "application/json", nil)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var detail repo.ItemDetailContext
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &detail))
		require.Equal(t, visible, detail.Records.Ownership)
	}
	lookup, failed := o.callAs(federated.Raw, "vehicles_coverage_lookup", map[string]any{"id": item})
	require.False(t, failed, lookup)
}

func TestMCPCodeModeNestedCallsShareRateBudget(t *testing.T) {
	o := newMCPOwner(t, func(cfg *config.Config) {
		cfg.MCP.RateLimitEnabled = true
		cfg.MCP.RateLimitRPM = 1
		cfg.MCP.RateLimitBurst = 3
	})
	// One direct call plus the Code Mode wrapper leaves one nested call.
	o.ok("currency_list", nil)
	text := o.ok("codemode_read", map[string]any{"code": `
		call("currency_list", {});
		try {
			call("currency_list", {});
			return {allowed: true};
		} catch (e) {
			return {allowed: false, code: e.code, retry: e.retryAfterSeconds};
		}
	`})
	var result struct {
		Result struct {
			Allowed bool   `json:"allowed"`
			Code    string `json:"code"`
			Retry   int    `json:"retry"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	require.False(t, result.Result.Allowed)
	require.Equal(t, "rate_limited", result.Result.Code)
	require.Positive(t, result.Result.Retry)
}

func TestDetailEditDuringGaragePause(t *testing.T) {
	o := newContactOwner(t, func(cfg *config.Config) { cfg.Garage.EmergencyStop = true })
	enableTestGarage(t, o)
	id := o.create("items_create", map[string]any{"name": "Before"})
	path := "/entities/" + id.String() + "/detail-edit"
	read := func() repo.DetailDraft {
		r := garageRequest(o, o.token, http.MethodGet, path, "application/json", nil)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var draft repo.DetailDraft
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &draft))
		return draft
	}
	put := func(payload map[string]any, status int) {
		payload["fieldToken"] = read().FieldToken
		b, err := json.Marshal(payload)
		require.NoError(t, err)
		r := garageRequest(o, o.token, http.MethodPut, path, "application/json", strings.NewReader(string(b)))
		require.Equal(t, status, r.Code, r.Body.String())
	}
	put(map[string]any{testServiceRequestKey: "inventory-pause", "item": map[string]any{"id": id, "name": "After", testEnergyQuantity: 1}}, http.StatusOK)
	require.Equal(t, "After", read().Item.Name)
	put(map[string]any{testServiceRequestKey: "vehicle-pause", "vehicle": map[string]any{"kind": "automobile", testServiceRequestKey: "vehicle-pause"}}, http.StatusConflict)
	require.Nil(t, read().Vehicle)
}
