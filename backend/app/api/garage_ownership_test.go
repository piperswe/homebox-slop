package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestGarageOwnershipRESTAndMCPRedaction(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Ownership parity fixture"})
	path := "/api/v1/entities/" + item.String() + "/garage-ownership"
	do := func(method, path string, tenant uuid.UUID, body any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", tenant.String())
		w := httptest.NewRecorder()
		o.r.ServeHTTP(w, req)
		return w
	}
	const privateTitle = "Contract redaction fixture"
	const contact = "PRIVATE claim email"
	const plate = "PRIVATE-PLATE"
	warranty := do(http.MethodPost, path+"/warranties", o.gid, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "coverage"}, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "factory", Name: privateTitle, ClaimContact: contact, WarrantyTerms: garage.WarrantyTerms{Lifetime: true},
		},
	})
	require.Equal(t, http.StatusCreated, warranty.Code, warranty.Body.String())
	renewal := do(http.MethodPost, path+"/renewals", o.gid, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "renewal"}, GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "registration", Jurisdiction: "TX", EffectiveOn: "2026-01-01", ExpiresOn: "2090-01-01", Reference: "PRIVATE reference",
		},
		Plate: &repo.GaragePlateFields{Jurisdiction: "TX", Plate: plate, EffectiveOn: "2026-01-01"},
	})
	require.Equal(t, http.StatusCreated, renewal.Code, renewal.Body.String())
	rest := do(http.MethodGet, path, o.gid, nil)
	require.Equal(t, http.StatusOK, rest.Code, rest.Body.String())
	require.Equal(t, "private, no-store", rest.Header().Get("Cache-Control"))
	require.Contains(t, rest.Body.String(), plate)
	require.Contains(t, rest.Body.String(), contact)

	const tool = "vehicles_coverage_lookup"
	direct := o.ok(tool, map[string]any{"id": item})
	mode := o.ok("codemode_read", map[string]any{"code": `return call("vehicles_coverage_lookup", {id: "` + item.String() + `"});`})
	for _, result := range []string{direct, mode} {
		require.Contains(t, result, "lifetime")
		require.Contains(t, result, "2090-01-01")
		require.NotContains(t, result, privateTitle)
		require.NotContains(t, result, "PRIVATE")
	}
	other, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other ownership collection", o.uid)
	require.NoError(t, err)
	missing := do(http.MethodGet, path, other.ID, nil)
	require.Equal(t, http.StatusNotFound, missing.Code, missing.Body.String())
	o.fails(tool, map[string]any{"id": uuid.New()}, "not_found")
}
