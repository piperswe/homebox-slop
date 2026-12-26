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

func TestGarageAdoptRecordedWheelWarranty(t *testing.T) {
	owner := newContactOwner(t)
	enableTestGarage(t, owner)
	item := owner.create("items_create", map[string]any{"name": "Recorded tire warranty"})
	other := owner.create("items_create", map[string]any{"name": "Different tire"})
	wheel, err := owner.a.db.GarageWheelItem.Create().SetItemID(item).SetKind(garage.TireKind).
		SetWarrantyDistance("40000").SetWarrantyUnit("mi").SetWarrantyMonths(36).SetWarrantyNotes("PRIVATE older receipt").Save(t.Context())
	require.NoError(t, err)
	path := func(id uuid.UUID) string {
		return "/api/v1/entities/" + id.String() + "/garage-ownership/warranties/adopt-wheel"
	}
	send := func(id uuid.UUID, body repo.GarageWheelWarrantyAdoption) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path(id), bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+owner.token)
		req.Header.Set("X-Tenant", owner.gid.String())
		response := httptest.NewRecorder()
		owner.r.ServeHTTP(response, req)
		return response
	}
	redacted := owner.ok("vehicles_wheel_item", map[string]any{"id": item})
	require.NotContains(t, redacted, "40000")
	require.NotContains(t, redacted, "PRIVATE")
	command := repo.GarageWheelWarrantyAdoption{SourceID: wheel.ID,
		ServiceCommand: repo.ServiceCommand{ExpectedRevision: wheel.Revision, RequestKey: "adopt-wheel"},
		GarageCoverageFields: repo.GarageCoverageFields{Kind: "tire", Name: "Previous tire warranty", Notes: wheel.WarrantyNotes,
			WarrantyTerms: garage.WarrantyTerms{DurationMonths: 36, UsageLimit: "40000", UsageUnit: "mi", UsageMode: garage.UsageRelative, UsageSource: garage.UsageMounted}}}
	foreign := send(other, command)
	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())
	saved := send(item, command)
	require.Equal(t, http.StatusCreated, saved.Code, saved.Body.String())
	require.Equal(t, "private, no-store", saved.Header().Get("Cache-Control"))
	const lookup = "vehicles_coverage_lookup"
	coverage := owner.ok(lookup, map[string]any{"id": item})
	require.Contains(t, coverage, "40000")
	require.Contains(t, coverage, "uncertain")
	require.NotContains(t, coverage, "PRIVATE")
	require.NotContains(t, coverage, wheel.ID.String())
}
